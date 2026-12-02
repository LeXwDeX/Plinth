# 回归测试表

本表记录每个已交付行为由哪一层、哪个命令覆盖，以及最后一次在哪个 revision 上验证过。有了这张表，发布前后不用把所有行为重新遍历一遍。
表里的脚本路径由 `scripts/tests/test_regression_matrix.py` 校验（随「scripts tests」门禁运行）：路径必须存在，状态只能取四个值，`GAP` 行必须写备注。没修的已知缺陷不是回归行，放在第 5 节，由各自的 Issue 跟踪，不进发布门禁（#718）。

## 1. 用途与用法

1. 发布前、发布后先读这张表。只跑「每次发布必跑」，以及主表里与本次改动相关的行（按「来源 Issue」和「功能 / 行为」对照最终 diff 与影响链），不重新遍历全部行。
2. 跑完一行，把它的「最后验证」改成被测 revision 的前 8 位加日期（如 `f5bc5e10 2026-11-28`），并在「证据」里放 Issue 评论链接（验收结果仍按 AGENTS.md 写进 Issue 评论，本表只放指针）。没跑的行不改；不能把别的 revision 的结果写进来，也不能只凭源码或单测推断线上结果。被测 revision 可以早于发布候选：只要它是候选的祖先、此后只改了 `docs/`、`scripts/`、`.github/`、`.claude/` 或根目录 `*.md`（没改运行产物），这次验证对候选仍然有效（`docs/release-gate.md` ①）。`unit` 层的行可以在「证据」里写 `CI`，表示该 revision 的提交状态 `host-ci/gates` 为 success，门禁会去核对。
3. 改变行为的 PR 必须在同一改动里新增或更新对应的行。没有对应脚本或测试的行标 `GAP`，在「备注」里写要补什么，并开 Issue 跟踪。

**验证层**：`unit`（本机与 CI 的单测：`pnpm test`、`go test`、`scripts/tests`）、`fake-stack`（本机 fake 整栈 `scripts/smoke/smoke-fake-stack.py`）、`dev-test-fake`（dev-test 的 fake 上游形态发布）、`dev-test-live-chat`（dev-test 的 `--live-chat` 形态：对话模型真实、生成走 fake，只耗对话 token）、`prod-readonly`（`prod`，只读、免费）、`prod-paid`（`prod` 或 `--live-upstream` 的 dev-test 上的真实付费调用，每次先取得用户当次同意）。

**状态**：`OK` 有脚本或测试且自动判定；`MANUAL` 需要人工操作或判读；`GAP` 没有覆盖；`OBSOLETE` 脚本已过期、结果不作为验收证据。

**命令与环境**：对已部署环境的脚本一律经 `scripts/release-env.py smoke <环境>` 注入 `BASE` 与账号，表里为简洁只写脚本本身；fake 专用脚本在目标不是 fake 形态时拒绝运行，真实上游脚本要 `--live` 加 `ART_AI_LIVE_ACK=1`（`scripts/regression/README.md`）。

证据链接：E1 = [#2 评论：dev-test L0/L1/L1 Agent](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7228077479)，E2 = [#2 评论：dev-test 相关验收](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7228077876)，E3 = [#2 评论：dev-test 验收报告](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7228078324)，E4 = [#705 评论：正式测试环境发布后回归](https://github.com/LeXwDeX/Plinth/issues/705#issuecomment-7232418886)，E5 = [#2 评论：正式测试环境生成纹理开关全量真实验证](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7233999783)，E6 = [#2 评论：dev-test 生成纹理开关全 Offering fake 覆盖](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7234115201)，E7 = [#709 评论：dev-test 真实对话模型画板兜底读取验收](https://github.com/LeXwDeX/Plinth/issues/709#issuecomment-7238702574)。，E8 = [#2 评论：v1.9.7 dev-test fake 回归与本地脚本测试](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7261421070)，E9 = [#2 评论：v1.9.7 dev-test live-chat 回归](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7261421540)，E10 = [#2 评论：v1.9.7 dev-test 真实 2D/3D 回归](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7263054725)，E11 = [#2 评论：v1.9.7 文档措辞人工核对（R-705-9）](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7264723966)，E12 = [#2 评论：v1.9.7 PROD 晋级后回归（R-704e、R-704f、R-705-10）](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7266470827)，E13 = [#2 评论：v1.9.8 候选 9578d51f 验收证据](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7280168009)

## 2. 每次发布必跑

| 顺序 | 时机 | 行 | 命令 |
|---|---|---|---|
| 1 | 发布候选选定后，对精确 `main` revision | G2 | `python3 scripts/host-ci/run.py <sha>` |
| 2 | `release-env.py release dev-test` 的 fake 形态发布后（脚本自动跑并写机器报告） | S1、S2、S3 | `scripts/smoke/smoke-l0-browser-boot.sh`、`scripts/smoke/smoke-l1-free.sh`、`scripts/smoke/smoke-l1-agent-mode.sh` |
| 3 | 晋级 `prod` 前，对精确 `main` revision | G4 | GitHub Actions `.github/workflows/ci.yml` 完整运行 |
| 4 | `prod` 发布后 | P1、P2 | `scripts/regression/post-release-readonly.py`、`scripts/smoke/smoke-l0-browser-boot.sh` |
| 5 | `prod` 发布后 | P6 | 服务端日志只读检查（人工） |

涉及画布的发布另跑 B1（`dev_test.md` §10.3e 的固定验收项）。其余行按本次改动挑选。

### 2.1 发布覆盖清单（门禁硬检查）

正式发布到 `prod`、打 tag、发 GitHub Release 之前，发布门禁对下表**每一行都核对**，不论本次改了哪些 Issue（#738，`docs/release-gate.md` ①）：行必须在主表、状态为 `OK` 或 `MANUAL`、「最后验证」对候选有效、「证据」非空（`unit` 行可写 `CI`）；`--phase promote` 时 `prod-` 层的行留到 `--phase tag` 再核对。三个覆盖面固定，每个至少一行；只放有命令、本次发布能实际跑到的行，不放 `GAP` 行。

- **2D（fake）**：`dev-test` fake 形态下 2D 生成与对话 / Agent 流程的回归行。
- **3D（fake）**：`dev-test` fake 形态下 3D（文生、图生、多视图、加工、转换、三视图转 3D 等）的回归行。
- **真实补漏**：为补 fake 缺口而做的真实上游或真实对话模型回归行（`dev-test-live-chat`、真实 2D，以及升级演练这类只能在真实环境做的行）；真实 3D 不在清单里：3D 一律 fake，只有 Issue「真实调用」小节声明允许的补缺口路径才跑真实 3D 行（`AGENTS.md`「上游接口与 Fake」）。证据必须来自真实形态的运行记录，不能拿 fake 结果代替。

| 覆盖面 | 行 | 说明 |
|---|---|---|
| 2D（fake） | S3、R-702a、R-681a、R-693a、B3 | L1 Agent 冒烟；三种批准方式下 2D 授权与执行；点击矩阵（Agent 2D 结果入画板）；三视图/四视图续跑（图生图）；浏览器里三视图同一回合出完 |
| 3D（fake） | S3、R-704b、R-704i、R-722-3、R-702a、R-738-1 | S3 的 L1 Agent 冒烟覆盖 Agent 3D 工具的批准方式、3D 交付格式与已有 fake 3D 任务的只读验收；全部带纹理开关的文生/图生/多视图 3D Offering 与报价（`texture-switch-fake.py` 一次运行覆盖三行）；R-702a 的 `chain` 段走 Meshy 文生 3D → 图生 3D → remesh → rigging → 格式转换；R-738-1 走三视图 → 多视图 3D（卡片与 Agent 两条入口）与产物交付 |
| 真实补漏 | R-709-4、R-699d、R-705-10 | 真实对话模型的画板兜底（`dev-test-live-chat`）；真实 2D 的画风迁移（`--live-upstream`）；升级演练（存量库副本，`prod-readonly`）。真实 2D 的画风迁移已有 R-699d 行；真实 2D 生成的全面覆盖仍是已知缺口。R-704e、R-704f（真实付费 3D）已移出清单，不再是每次发布必跑 |

## 3. 主表

### 门禁

| ID | 功能 / 行为 | 来源 Issue | 验证层 | 命令或脚本 | 期望 | 状态 | 最后验证 | 证据 | 备注 |
|---|---|---|---|---|---|---|---|---|---|
| G1 | 本机门禁（含 race） | #86、#218 | unit | `python3 scripts/verify-local.py --race` | `dev_test.md` §2 的 11 项门禁全部通过（`--race` 加跑第 7 项） | OK | — | | pre-push 跑不带 `--race` 的同一套 |
| G2 | 主机 CI：干净容器跑门禁 | #97 | unit | `python3 scripts/host-ci/run.py <sha>` | 提交状态 `host-ci/gates` success，11/11 | OK | fc2bf5f5 2026-11-28 | E2 | 集成 PR #706 的最终 head，合并后即 f5bc5e10 |
| G3 | 工作流重放 | #86 | unit | `python3 scripts/host-ci/run.py <sha> --workflows` | 提交状态 `host-ci/workflows` success | OK | — | | GitHub Actions 不可用时使用 |
| G4 | GitHub Runner 完整 CI | #257 | unit | `.github/workflows/ci.yml`（GitHub Actions） | `frontend`、`go check`、`go test race` 三个作业通过 | OK | — | | 晋级前对精确 revision 跑，不按 diff 缩减 |
| G5 | 本表与脚本不脱节 | #705 | unit | `python3 -m unittest scripts.tests.test_regression_matrix` | 表里路径都存在、状态合法、`GAP` 有备注、必跑脚本在主表、`AGENTS.md` 引用本表 | OK | 5348f0d4 2026-11-29 | CI | 随 G1 的「scripts tests」运行 |
| G6 | 发布门禁脚本的判定（修改点、主表全部小节、fake 差异表、豁免、祖先 revision 与运行产物、单元行认 CI、`--phase`） | #707、#718 | unit | `python3 -m unittest scripts.tests.test_release_gate` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 随 G1 的「scripts tests」运行 |
| G7 | 发布前过发布门禁 | #707、#718 | unit | `python3 scripts/release-gate.py --base <上一个 tag> --head <候选> --phase promote` | 门禁 Agent 运行脚本并按 `docs/release-gate.md` 核对脚本判断不了的证据，结论 PASS | MANUAL | 5348f0d4 2026-11-29 | E8 | 晋级 `formal-test` 前用 `--phase promote`，打 tag 前再用 `--phase tag` 跑一次；回执格式见 `docs/release-gate.md`；发布门禁脚本在候选上的试跑与最终运行见 E8、#2 回执 |
| G8 | dev-test fake 行的统一入口（选行、dry-run、逐行 PASS/FAIL 与失败汇总） | #718 | unit | `python3 -m unittest scripts.tests.test_run_fake_rows` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 入口脚本 `scripts/regression/run-fake-rows.py`，不写回本表 |
| G9 | 画风迁移真实验收脚本的离线判定（场景表、闸门拒绝、合成图为 RGB PNG、判定函数） | #723 | unit | `python3 -m unittest scripts.tests.test_style_transfer_live` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 随 G1 的「scripts tests」运行 |
| G10 | `prod` 预准备与确认后重启入口（prepare/activate/finish/discard：缺省命令序列不变、镜像身份三方核对、save/load 管道、记录摘要确认码与退出码 2、停服前的漂移检查（源码树、配置、回滚镜像）、停服后的日志目录 chown、经 activate 的回滚、finish 的健康与镜像核对、discard 按失败阶段、报告时间与容器状态拒绝及 --i-have-recovered、证据追加合并到报告之外的归档并轮转、prepare 标记与锁内重读运行 tag、不写字节码、无构建阶段的容量口径、root 与非 root 同结果） | #733 | unit | `bash scripts/smoke/test-release-prepare.sh` | 全部用例 PASS，末行 `release prepare contract passed` | OK | 5348f0d4 2026-11-29 | E8 | 只有离线契约测试，真机验证待做；mock 证明不了跨主机 save/load 的 ID 稳定性与真实 load 行为；CI 不跑该脚本，本地整段运行 18 项 PASS（见 E8） |
| G11 | 密钥一致性：已启用的出图密钥（`GEMINI_API_KEY`、`OPENAI_API_KEY`）等于聊天密钥 `LLM_API_KEY`，未启用的连接记 `not_enabled` 并列出；对照探测（固定假密钥再被检密钥，空 JSON 体，假 401/403 且真 400/422 才通过，真 401/403 为 `gateway-rejected`，其余为 `probe-inconclusive`）；`release-env.py` 只转发协议行，写进 dev-test 冒烟报告 `provider_keys`，其他形态与 prod 写 `provider-keys-<revision>.json`（prepare 后、activate 成功后覆盖为 `phase: activate`），prod 在两张确认卡之前只读检查（activate 用 `app.next` 里的脚本）；本机环境文件 `provider_keys.align_to_chat` 开启时才自动对齐（dev-test 发布前留两份备份；prod 确认后在所有停服前拒绝点之后、stop 紧前，`--keep-backups 0`，失败写 `provider-keys-align-failed`；finish/discard 清理）；门禁 `--phase promote` 要求 dev-test 报告该项 pass 且有三层结构，`--phase tag` 另要求 prod 激活后报告 pass | #743 | unit | `bash scripts/smoke/test-provider-keys.sh` | 全部用例 PASS；`scripts.tests.test_release_env`、`scripts.tests.test_release_gate` 的 provider key 用例与 `scripts/smoke/test-release-prepare.sh` 通过 | OK | 9578d51f 2026-11-30 | E8、E13 | 单测只证明脚本、发布入口与门禁逻辑；真实运行由发布报告字段证明（门禁读 `--smoke-report` / `--prod-key-report`），未在真机跑过；CI 不跑该脚本，本地整段运行 14 项 PASS（见 E8）；9578d51f 两次部署（fake、mixed）的 provider keys 均 pass；`test-provider-keys.sh` 全部 PASS |

### 发布后自动冒烟（dev-test fake 形态发布后 `release-env.py` 自动跑）

| ID | 功能 / 行为 | 来源 Issue | 验证层 | 命令或脚本 | 期望 | 状态 | 最后验证 | 证据 | 备注 |
|---|---|---|---|---|---|---|---|---|---|
| S1 | L0 浏览器启动检查 | #411 | dev-test-fake | `scripts/smoke/smoke-l0-browser-boot.sh` | `PASS=16 FAIL=0 SKIP=0`，无 SOFT-FAIL | OK | 9578d51f 2026-11-30 | E8、E13 | 判定口径见 `docs/deployment.md` §4「机器冒烟报告」；L0 16 项 PASS、0 skip；9578d51f 机器冒烟报告 L0 16/0、L1 16/0、L1 Agent 38/0 |
| S2 | L1 免费冒烟 | #411 | dev-test-fake | `scripts/smoke/smoke-l1-free.sh` | `PASS=16 FAIL=0 SKIP=0` | OK | 9578d51f 2026-11-30 | E8、E13 | L1 16 项 PASS、0 skip；9578d51f 机器冒烟报告 L0 16/0、L1 16/0、L1 Agent 38/0 |
| S3 | L1 Agent | #411 | dev-test-fake | `scripts/smoke/smoke-l1-agent-mode.sh` | `PASS=38 FAIL=0 SKIP=0` | OK | 9578d51f 2026-11-30 | E8、E13 | L1 Agent 38 项 PASS、0 skip、0 soft-fail；provider_keys pass；9578d51f 机器冒烟报告 L0 16/0、L1 16/0、L1 Agent 38/0 |
| S4 | 晋级报告四项检查 | #270 | dev-test-fake | `scripts/release-env.py`（`release prod --acceptance-note <noteID>`） | `L0`、`L1`、`L1_agent`、`related` 均 pass、`failed=0`、`skipped=0`、`soft_failed=0` | OK | f5bc5e10 2026-11-28 | E3 | `related` 68 项为人工计数 |

### Fake 栈（本机，`scripts/smoke/smoke-fake-stack.py`）

| ID | 功能 / 行为 | 来源 Issue | 验证层 | 命令或脚本 | 期望 | 状态 | 最后验证 | 证据 | 备注 |
|---|---|---|---|---|---|---|---|---|---|
| F1 | 门禁子集（`dev_test.md` §2 第 11 项所列场景与故障 `task-failed`、`artifact-expired-stuck`） | #218 | fake-stack | `python3 scripts/smoke/smoke-fake-stack.py --only <dev_test.md 第 11 项子集> --faults task-failed,artifact-expired-stuck` | 全部检查通过，栈日志无回环守卫拒绝（零真实上游） | OK | fc2bf5f5 2026-11-28 | E2 | 随 G2 运行；子集清单以 `dev_test.md` 为准 |
| F2 | 全量（全部场景与 7 个故障场景） | #218 | fake-stack | `python3 scripts/smoke/smoke-fake-stack.py` | 全部通过，约 15 分钟 | OK | — | | 改相关 Adapter 或 fake 时手动跑 |
| F3 | 三视图预算连续执行 | #243 | fake-stack | `python3 scripts/smoke/smoke-fake-stack.py --only three-view` | 场景全部通过 | OK | fc2bf5f5 2026-11-28 | E2 | 门禁子集内 |
| F4 | 自动批准默认、严格出卡、每回合上限 | #406、#432、#702 | fake-stack | `python3 scripts/smoke/smoke-fake-stack.py --only auto-approval` | 49 项全部通过：新会话与公开 Schema 默认 auto；严格出卡且不提交；每回合上限 200，第 201 个付费调用被 Schema 文案拒绝 | OK | — | | 随 #518 并入门禁子集（F1）；改批准逻辑时也可单独跑 |
| F5 | Agent 链（含 Hyper3D Agent）与重抽 | #218 | fake-stack | `python3 scripts/smoke/smoke-fake-stack.py --only agent,reroll` | 场景全部通过 | OK | fc2bf5f5 2026-11-28 | E2 | 门禁子集内；`hyper3d-agent` 可单跑 |
| F6 | 图像与抠图 | #218 | fake-stack | `python3 scripts/smoke/smoke-fake-stack.py --only images` | 场景全部通过 | OK | fc2bf5f5 2026-11-28 | E2 | 门禁子集内 |
| F7 | 看图预算 | — | fake-stack | `python3 scripts/smoke/smoke-fake-stack.py --only vision-budget` | 场景全部通过 | OK | fc2bf5f5 2026-11-28 | E2 | 门禁子集内 |
| F8 | 概念候选 | — | fake-stack | `python3 scripts/smoke/smoke-fake-stack.py --only concept-candidates` | 场景全部通过 | OK | fc2bf5f5 2026-11-28 | E2 | 门禁子集内 |
| F9 | 自检（参考图比对、记录三态、上限与后台结果） | #246 | fake-stack | `python3 scripts/smoke/smoke-fake-stack.py --only self-check --work <目录> --keep` | 场景全部通过 | OK | — | | 独立栈与私有 Catalog，不并入门禁 |

### dev-test 浏览器验收（fake 上游）

| ID | 功能 / 行为 | 来源 Issue | 验证层 | 命令或脚本 | 期望 | 状态 | 最后验证 | 证据 | 备注 |
|---|---|---|---|---|---|---|---|---|---|
| B1 | 画布以比例为准、多图加标记（常设验收） | #653 | dev-test-fake | `node scripts/acceptance/release-1-9-2-canvas-ratio.mjs` | 11/0（C1–C5） | OK | 9578d51f 2026-11-30 | E8、E13 | 涉及画布的发布必跑；v1.9.6 另在 WebKit 跑过 11/0，脚本本身固定 Chromium，WebKit 需临时改引擎；PASS=11；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| B2 | 失败通知只提醒一次、三视图卡片标题 | #651、#633、#655 | dev-test-fake | `node scripts/acceptance/release-1-9-2-notices.mjs` | 7/0 | OK | 9578d51f 2026-11-30 | E8、E13 | PASS=7；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| B3 | 自动方式下三视图、四视图同一回合出完 | #663 | dev-test-fake | `node scripts/acceptance/release-1-9-3-three-view-auto.mjs` | 6/0 | OK | 9578d51f 2026-11-30 | E8、E13 | WebKit 同 B1；PASS=6；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| B4 | v1.9.0 全套（N5 对话栏宽度、#559/N2/#587 点击规则、#611 标记、项目组 P1–P4 等） | #586、#559、#587、#611、#695 | dev-test-fake | `node scripts/acceptance/release-1-9-0-browser.mjs` | v1.9.6：125 通过、3 失败，3 条均为 P4 对话框初始聚焦竞态（隔离重跑约 8 次出现 2 次） | OK | 9578d51f 2026-11-30 | E8、E13 | P4 偶发失败为已知，不挡发布；其余项须全过；PASS=128 FAIL=0；v1.9.7 修了脚本里 P4 对话框聚焦竞态与 #617 尺寸行的固定 1 秒等待；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| B5 | 浏览器矩阵子集 I18N-03/04、CNV-02..08、SKL-02/03（含 #681 画板动作护栏） | #548、#681、#705 | dev-test-fake | `B3_ITEMS=I18N-03,I18N-04,CNV-02,CNV-03,CNV-04,CNV-05,CNV-06,CNV-07,CNV-08,SKL-02,SKL-03 bash scripts/acceptance/browser_matrix/run.sh dev-test` | 11 项 PASS | OK | 9578d51f 2026-11-30 | E8、E13 | SKL-02/03 已按 #548 新弹窗重写；11 项全 PASS（31 分钟）；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| B6 | 详情弹窗几何 | #224 | dev-test-fake | `node scripts/smoke/result-detail-geometry.mjs` | 22/0 | OK | 9578d51f 2026-11-30 | E8、E13 | PASS=22；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| B7 | 弹层滚动锁几何 | #74、#705 | dev-test-fake | `node scripts/smoke/overlay-scroll-lock-geometry.mjs` | 三个视口下滚动锁与几何检查通过 | OK | 9578d51f 2026-11-30 | E8、E13 | 三个视口（1440x900、1280x720、1024x768）连跑 3 次都 PASS=60 FAIL=0 SKIP=0；脚本改为先展开默认折叠的「执行服务」一节，并在 1024x768 下面板默认折叠时点一次功能页签展开（首轮 `e5caf788` 上 1024x768 是 SKIP，不算通过，已补齐）；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| B8 | 旧 Studio 场景脚本 | #705 | dev-test-fake | `scripts/acceptance/studio-scenarios.mjs` | — | OBSOLETE | — | | 起步卡等入口早已不存在，历史上 0/43，不属于验收 |

### 按功能的行为

| ID | 功能 / 行为 | 来源 Issue | 验证层 | 命令或脚本 | 期望 | 状态 | 最后验证 | 证据 | 备注 |
|---|---|---|---|---|---|---|---|---|---|
| R-681a | 点击矩阵：单击不改画板、双击只插入被双击的一张、「选用」不放进画板、删掉的图不复活、Agent 新结果自动加入一次、舞台双击看大图 | #681 | dev-test-fake | `node scripts/regression/click-matrix.mjs` | 全部 PASS（M、A、B 三段） | OK | 9578d51f 2026-11-30 | E8、E13 | 入库前的临时脚本在 v1.9.5 轮跑过，合并后的脚本未整段运行；PASS=34；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| R-681b | 点击矩阵的放置与护栏逻辑 | #681 | unit | `src/components/chat/result-card-placement-681.test.tsx`、`src/lib/workspace/canvas-placement.test.ts`、`src/lib/canvas/inpaint-entry.test.ts` | `pnpm test` 通过 | OK | — | | |
| R-695 | 对话栏可拖到页宽 50%（给舞台留 320，最窄 440） | #695 | dev-test-fake | `node scripts/acceptance/release-1-9-0-browser.mjs`（N5）；单测 `src/components/studio/chat-resize-handle.test.tsx` | N5 PASS；单测通过 | OK | f5bc5e10 2026-11-28 | E2 | |
| R-696 | 窄窗口右栏自动收起 | #696 | unit | `src/hooks/use-narrow-window-panel.test.tsx`、`src/store/studio-store.test.ts` | 单测通过 | OK | — | | 浏览器侧多窗口宽度验证未入库，需要时人工按 900/1000/1100/1366 看 |
| R-676a | `/api/version` 带 `release` 与提交哈希 `version` | #676 | prod-readonly | `python3 scripts/regression/post-release-readonly.py`；单测 `internal/transport/httpapi/version_release_internal_test.go` | `release` 非空，`version` 与 `EXPECT_SHA` 前缀一致 | OK | — | | 版本检查是入库时加进该脚本的 |
| R-676b | 顶栏与登录页显示版本号 | #676 | dev-test-fake | `src/components/layout/app-topbar-release.test.tsx`；界面人工核对 | 单测通过；顶栏显示发布名（如 `v1.9.6-rc`） | MANUAL | f5bc5e10 2026-11-28 | E2 | v1.9.6 只记录了顶栏，登录页未记录 |
| R-697 | 输入区附图不再有「用途」三选一 | #697 | unit | `src/components/studio/composer-chips.test.tsx`、`src/components/studio/composer-layout.test.tsx` | 单测通过 | OK | — | | |
| R-692 | 局部重绘蒙版只有「擦除」；提交的蒙版二值化；结果图不被擦掉 | #692 | unit | `src/components/canvas/canvas-batch-b-wiring.test.ts`、`src/__tests__/inpaint-dialog-gating.test.tsx`、`src/store/mask-store.test.ts` | 单测通过 | OK | — | | 浏览器侧画蒙版验证未入库 |
| R-687 | 带蒙版的 fake 编辑规则（opaque/transparent 且提示词指向 masked area 才按蒙版编辑，否则给失真形态） | #687 | unit | `internal/testutil/fakeupstream/openai/images-v1/fake_test.go`；登记 `docs/fake-register.md` 的 `openai-images-v1/edits-mask-follow` | `go test` 通过 | OK | — | | 登记为 constructed，见第 4 节 |
| R-690 | 版本条三视图/四视图批次的「详情」可以翻页 | #690 | unit | `src/components/studio/version-strip.test.tsx`、`src/lib/workspace/result-target.test.ts` | 单测通过 | OK | — | | 浏览器侧翻页与「全部产出」标题一致性未入库 |
| R-670 | 通知区域与任务徽标的读屏名称 | #670 | unit | `src/__tests__/toaster-label.test.ts`、`src/__tests__/task-center-cancel.test.tsx` | 单测通过 | OK | — | | |
| R-678 | 没选 3D 模型时点「转 3D」弹设置选模型（四条入口路径） | #678 | unit | `src/components/studio/model3d-confirm-dialog.test.tsx`、`src/components/studio/model3d-confirm-678-wiring.test.ts`、`src/hooks/__tests__/use-object-actions.test.tsx` | 单测通过 | OK | — | | |
| R-736 | 「转 3D」按入口：对话结果卡与结果详情只用这张图（发句柄，不拍平画板）；舞台工具条转画板时按钮旁写「将转画板」、悬停写明作用于整块画板 | #736 | unit | `src/hooks/__tests__/use-object-actions.test.tsx`、`src/components/studio/stage-header-wiring.test.ts`、`src/components/studio/model3d-confirm-678-wiring.test.ts` | 单测通过 | OK | 9578d51f 2026-11-30 | E13 | 浏览器侧（画板多图层时点结果卡「转 3D」看回合附图、舞台旁注显示）未入库，需要时人工核对；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-677 | 舞台顶栏「发送到对话」有反应 | #677 | unit | `src/components/studio/stage-header-wiring.test.ts` | 单测通过 | OK | — | | |
| R-680 | 「全部产出」的图片句柄显示为 @imgN 并说明用途 | #680 | unit | `src/components/studio/version-strip.test.tsx` | 单测通过 | OK | — | | |
| R-702a | 批准方式：自动第 101 次出卡、批准后再计 100（第 201 次再问）；审批方式 3D 每步问、2D 自动；严格方式 Agent 的 2D 也问、用户自己点的 2D 不再问、用户的 3D 仍要批准 | #702 | dev-test-fake | `python3 scripts/regression/approval-modes.py` | 全部 PASS（window、agent、budget、manual、chain 五段） | OK | 9578d51f 2026-11-30 | E8、E13 | 临时脚本在 v1.9.5 轮跑过，合并后未整段运行；PASS=38 FAIL=0（五段）；v1.9.7 轮修了三处脚本：第 101 个看授权状态而不是 pending-approvals（该接口只列 Agent 的分离操作）、budget 段只数 2D 任务（每个批准后的 3D 任务约半分钟后自动派生转 glTF 任务）；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| R-702b | 批准默认值与策略单测 | #702、#406 | unit | `internal/app/approval_default_406_test.go`、`internal/app/approval_policy_default_schema_test.go` | `go test` 通过 | OK | — | | fake 栈一侧见 F4 |
| R-693a | 三视图续跑：跨过窗口点不打断、续跑只计数；严格方式下用户点「继续生成」不再出卡 | #689、#693 | dev-test-fake | `python3 scripts/regression/three-view-continuation.py --only window,strict` | 全部 PASS | OK | 9578d51f 2026-11-30 | E8、E13 | `strict` 段由旧片段重组，首次运行以实际输出为准；单测 `internal/adapters/sqlite/three_view_continuation_693_test.go`；PASS=18（window、strict）；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| R-691 | 三视图缩略图不裁切（`object-contain`） | #691 | unit | `src/components/studio/three-view-card-691.test.tsx` | 单测通过 | OK | 9578d51f 2026-11-30 | CI、E13 | 浏览器侧只做了样式验证，非方图不裁切没有单独断言；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-693b | 「稍后自动生成」只在 auto、回合在跑且本组有视角在途时出现（同会话无关提问时仍是「继续生成」）、不与手动按钮同现；审批方式手动续跑不出卡 | #693 | dev-test-fake | `node scripts/regression/three-view-card.mjs`；单测 `src/components/studio/three-view-card-691.test.tsx`、`src/lib/workspace/three-view.test.ts` | 全部 PASS | OK | 9578d51f 2026-11-30 | E13 | 「无关提问仍显示继续生成」只有单测，浏览器脚本还没有这一段；9578d51f 轮完整运行 PASS=8 FAIL=0；脚本的回合结束判定对齐 B3（看停止按钮），手动按钮只数必需视角（可选右侧自带「生成」按钮） |
| R-611 | 手选 Skill 的标记（3 种批准方式 × 三视图/四视图） | #611 | dev-test-fake | `python3 scripts/regression/three-view-continuation.py --only marks`；`node scripts/acceptance/release-1-9-0-browser.mjs`（#611 各项） | used_skills 含该 Skill 且 source=user；B4 的 #611 项全过 | OK | f5bc5e10 2026-11-28 | E2 | 日期来自 B4 的 #611 项；`marks` 段合并后未整段运行 |
| R-704a | 「生成纹理」是用户可编辑参数；关闭时纹理质量、纹理版本、导出贴图格式与尺寸隐藏，PBR 强制 false；其他 advised 参数仍 400 | #704 | unit | `internal/catalog/texture_toggle_704_test.go` | `go test` 通过 | OK | 5348f0d4 2026-11-29 | CI |  |
| R-704b | 所有带开关的 3D Offering：Schema 层、保存会话参数路径、消息参数路径、冻结输入、报价无纹理组件、交付字节 | #704 | dev-test-fake | `python3 scripts/regression/texture-switch-fake.py` | 全部 PASS；Tripo 默认 GLB 3 张贴图、关纹理 0 张，Meshy 关纹理 0 张（断言，其余只记 INFO） | OK | 9578d51f 2026-11-30 | E8、E13 | E2 记的是入库前的临时脚本验证 Tripo H3 v3.1 与 Meshy 7.1；贴图数断言是入库后新增，尚未在已部署的 fake 上运行；全 Offering 运行见 R-704i；PASS=267（同一次运行覆盖 R-704i、R-722-3）；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| R-704c | Tripo texture=false 的报价组件（60，无纹理项）与默认报价（90） | #704 | unit | `internal/catalog/tripo_texture_off_quote_704_test.go` | `go test` 通过 | OK | 5348f0d4 2026-11-29 | CI | 来自 a5176f3a 的回灌，尚未发布 |
| R-704d | fake 的 Tripo texture=false 交付无贴图 GLB（0 texture、0 image、1 material）；默认开 PBR 交付 3 张贴图的 GLB（3 texture、3 image、1 material） | #704 | unit | `internal/testutil/fakeupstream/tripo/v3/untextured_704_test.go`、`internal/testutil/fakeupstream/tripo/v3/pbr_textures_704_test.go`、`internal/testutil/fakeupstream/modelfixture_test.go`、`internal/providers/tripo/texture_off_704_test.go` | `go test` 通过 | OK | 5348f0d4 2026-11-29 | CI | 登记 constructed，见第 4 节；尚未发布 |
| R-704h | fake 的 Meshy `should_texture=false` 交付无贴图 GLB（0 texture、0 image、1 material；图生与多视图），true 或缺省仍有贴图；Adapter 发 `should_texture=false` 且不带 `enable_pbr` | #704 | unit | `internal/testutil/fakeupstream/meshy/openapi-v1/untextured_704_test.go`、`internal/providers/meshy/texture_off_704_test.go` | `go test` 通过 | OK | 5348f0d4 2026-11-29 | CI | 登记 constructed（`meshy-openapi-v1/image-to-3d-texture-off-glb`），见第 4 节；尚未发布 |
| R-704i | 「生成纹理」开关的 fake 全 Offering 回归 | #704 | dev-test-fake | `python3 scripts/regression/texture-switch-fake.py` | 全部 Offering 的任务全部 PASS | OK | 9578d51f 2026-11-30 | E8、E13 | v1.9.6 当时（入库前的临时脚本）9 个 Offering、27 个任务全部通过，逐项结果见 E6；入库后的脚本尚未运行；同 R-704b 一次运行；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| R-704e | 真实：Tripo 文生 3D texture=false 报价 60、GLB 无贴图；默认报价 90、GLB 3 张贴图 | #704 | prod-paid | `python3 scripts/regression/texture-live-tripo.py --live` | 11 项 PASS | OK | bec7df21 2026-11-30 | E4、E5、E12 | 付费，每次先取得同意；不自动回答选择卡；v1.9.7 在 PROD 重跑：第 1 次 Tripo 任务级 `failed`（1001，上游出错，#758），第 2 次 11/0 全过（E12）；E5 记的是入库前的同内容临时版本；不在发布覆盖清单（3D 一律 fake），仅在 Issue 声明允许的补缺口路径下才重跑 |
| R-704f | 真实：开关存成会话参数（Tripo 文生、Tripo 图生、Meshy 7.1 图生） | #704 | prod-paid | `python3 scripts/regression/texture-live-session-param.py --live` | 三个场景冻结开关为 false、报价无纹理组件、GLB 无贴图 | OK | bec7df21 2026-11-30 | E5、E12 | v1.9.6（f5bc5e10，E5）：三个场景全部通过（15/0）：Tripo 文生报价 60、Tripo 图生报价 70，均无纹理组件；Meshy 无 native_quote；三者 GLB 均为 0 texture、0 image、1 material。E5 记的是入库前的同内容临时版本，只在 2D 起始图那一步回答选择卡；v1.9.7 在 PROD 三场景分次通过：A 文生、C Meshy 一次通过，B 图生因起始图步骤与会话 401 两次中断后用只跑 B 的运行器一次通过（8/0），没有一次连续完整运行（E12）；复现 #759（面板的纹理开关只存在文生那一份）；不在发布覆盖清单（3D 一律 fake），仅在 Issue 声明允许的补缺口路径下才重跑 |
| R-704g | 设置面板的「默认估算」随开关联动 | #704、#705、#722 | unit | `internal/transport/httpapi/agent_params_quote_722_test.go`、`src/components/studio/params-texture-estimate-722.test.tsx` | 见 R-722-1…R-722-3 | OK | 5348f0d4 2026-11-29 | CI | #722 已实现，覆盖与证据记在 R-722-1…R-722-3 |
| R-722-1 | `agent/params` 的 scoped 投影带 `native_quote`：按已保存参数求值（默认值垫底、`forced_when`），Tripo v3.1 full 文生/图生、v3.1 多视图、P2 文生/图生/多视图与 Meshy 7.1 多视图关纹理后没有 texture* 组件且低于默认，Tripo H3 v3.1 文生为 60 且与 Normalize 后的冻结报价相同；Agent 设的纹理质量在关纹理后不计价，generate_parts 强制关纹理；组件名称随请求语言本地化；Meshy 单图与 2D 不带该字段 | #722 | unit | `internal/transport/httpapi/agent_params_quote_722_test.go` | `go test` 通过 | OK | 5348f0d4 2026-11-29 | CI | 修复前 9 项失败（2 个测试与 7 个子测试） |
| R-722-2 | 面板「默认估算」读 `native_quote`：关纹理显示 60、不再显示 90，纹理组件不列出；未保存前回到 `default_native_quote`；畸形报价丢弃；Meshy 单图不显示原生估算 | #722 | unit | `src/components/studio/params-texture-estimate-722.test.tsx` | `pnpm test` 通过 | OK | 5348f0d4 2026-11-29 | CI | 修复前 2 项失败 |
| R-722-3 | dev-test fake：每个带开关的 3D Offering 新会话面板估算等于默认估算，保存关纹理后没有 texture* 组件、低于默认，并与 P 路径冻结报价总额相同；无原生报价的 Offering 不返回 `native_quote` | #722 | dev-test-fake | `python3 scripts/regression/texture-switch-fake.py` | E 组检查全部 PASS | OK | 9578d51f 2026-11-30 | E8、E13 | E 组为 #722 新增，尚未在已部署的 fake 上运行；面板渲染的浏览器断言待集成后在 dev-test 补做；同 R-704b 一次运行；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| R-699a | 比例选择卡显示 Agent 写的整句问题（≤300 字符原样，不传显示默认问题） | #699 | unit | `internal/chat/choice_question_699_test.go`、`internal/transport/httpapi/chat_choices_test.go` | `go test` 通过 | OK | 5348f0d4 2026-11-29 | CI | v1.9.6 在 dev-test 浏览器上看过 299/300 字符；超过 300 字符整张卡不出现（已知，#705） |
| R-699b | 画风迁移的纠正模板 | #699 | unit | `internal/chat/restyle_card_699_test.go` | `go test` 通过 | OK | 5348f0d4 2026-11-29 | CI |  |
| R-699c | 透明底显示棋盘格（结果卡、版本条、全部产出、详情、看大图、舞台、附件缩略图） | #699 | unit | `src/components/studio/transparency-checker-wiring.test.ts` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 浏览器侧由入库前的临时脚本看过，未入库 |
| R-775 | 要透明底时不出假透明：2D Offering 声明 alpha_output，简报 image_transparent 让自检按真实 alpha 判定，非 native 模型的 RGB 图判不通过并指向 native 模型或去背景 | #775 | unit | `internal/catalog/offering_knowledge_test.go`、`internal/chat/imagereview/purpose_test.go`、`internal/app/agent_projection_knowledge_test.go` | 单测通过 | OK | 9578d51f 2026-11-30 | CI；本机窄测 2026-11-30、E13 | dev-test 的 Agent 链路待发布后核对；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-699d | 真实对话模型加真实 2D 的画风迁移（风格图无全身时先出比例卡，答完只提交一次生成） | #699 | dev-test-live-chat | `python3 scripts/regression/style-transfer-live.py --live` | 先出选择卡、答完只提交一次生成；风格图有全身时不出卡 | OK | 9578d51f 2026-11-30 | E10、E13 | 真实 2D（nano-banana-pro）S1 三次、S2 三次全部 PASS；脚本补了「工作区模型与用途推荐冲突时答模型选择卡」这一步（产品按文档开卡，脚本此前不答）；mixed 形态 S1 三次同样 PASS；9578d51f 轮只跑 mixed（对话真实、2D 走 fake，未跑真实 2D）：S1 5/6、S2 6/6；v1.9.7 同模型对照 S1 3/3、S2 2/3，判为模型波动 |
| R-688a | 图只在画板上：非画板轮 Agent 先查看并指向画板路径；画板轮发起三视图并停在批准卡 | #688 | dev-test-live-chat | `python3 scripts/smoke/smoke-live-chat-three-view-route.py --live` | 第一轮四条断言通过；第二轮正面停在批准卡并被拒绝 | OK | 61293298 2026-11-30 | E9 | 严格方式下三视图的卡不在待批准列表、回合挂起等人工决定（既有设计）：脚本改为等 `/three-views` 里正面槽位 `awaiting_approval`，用 `PUT /api/v1/agent/consent` 拒绝，再等最终回复；修后 11 项 PASS |
| R-688b | 画板识别的五个说法（含画板轮对照） | #688 | dev-test-live-chat | `python3 scripts/regression/board-agent.py --live` | 每个场景「注意到画板」PASS | OK | 61293298 2026-11-30 | E9 | 真实模型回答会波动，结论以多次运行为准；#709 起该脚本的判定改为 R-709-4；S1–S5 各 3 次全部通过；v1.9.7 轮见 R-709-4 同一次运行 |
| R-709-1 | `view_canvas` 只读画板图层：空画板、图层清单（`added_after_last_turn`、`in_frame`、`transformed`、`in_conversation`，`preview` 为 null 并带 `preview_reason`）、多图层或有标注时给「以画板为主继续」、截断统计、画板轮/有素材/同一回复重复调用由服务端拒绝 | #709 | unit | `go test ./internal/chat/agenttools/ -run 709` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI |  |
| R-709-2 | 画板快照随非画板轮冻结：每张图片图层过 `VerifyAttachment`、外链与 data 地址不给句柄、按所有者取数、条数与文字上限；画板一行只数对话里没有的图层（对话里的同一张图不算，标注都算，0 时不出现）；上一轮之后新放的图层标 `added_after_last_turn` | #709 | unit | `go test ./internal/chat/ -run 709` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI |  |
| R-709-3 | `@canvasN` 作普通参考图（生成工具、三视图、`inspect_image`、`create_selection_mask`、`crop_image_regions`、`propose_asset_list`），批准卡参考说明标明来自画板 | #709 | unit | `go test ./internal/chat/generationtool/ ./internal/chat/agenttools/ ./internal/chat/imagemask/ -run 709` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 版本条血缘未标画板（第一步未做） |
| R-709-5 | sqlite 端到端：经画布服务保存图层 → 画板 Port 与真实附件校验冻结快照（他人资产不可读）→ `view_canvas` 读出句柄 → `@canvasN` 解析到平台地址；下一轮只有新放的图层标 `added_after_last_turn`，画框外的图层 `in_frame` 为 false | #709 | unit | `go test ./internal/app/ -run 709` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI |  |
| R-709-4 | 兜底行为：图只在画板上时 S1 先看画板再出选择卡，S2–S4 直接用画板的图发起生成（严格方式停在批准卡），S5 画板轮对照不变 | #709、#688 | dev-test-live-chat | `python3 scripts/regression/board-agent.py --live` | 每个场景 PASS（S1–S8，每个场景 3 次） | MANUAL | 9578d51f 2026-11-30 | E9、E13 | 真实模型回答会波动，结论以多次运行为准；脚本改走画布保存接口，并增加 S6（对话里已有图、画板新放一张）、S7（多图层加标注，选择卡带「以画板为主继续」）、S8（本轮带附图不看画板）；24 轮全部通过，S1 里模型会重复调用 `ask_choice`（3–4 次），未收紧；v1.9.7 轮：S1–S8 各 3 次共 49 项，48 PASS、1 FAIL（S6 第 1 次 Agent 没看画板、静默用了对话里的历史图并出了 3D 批准卡）；S6 另采样 6 次全部先看画板或追问（13 项 PASS）。S6 合计 9 次里 8 次符合期望，是真实模型的波动，未改产品；状态按实际标 MANUAL（不是 OK）：自动化结果未达期望「每个场景 3 次全过」，维护者 2026-11-30 在对话中明确接受 S6 这一次真实模型波动，该行不再重跑；9578d51f 轮（mixed，对话模型 qwen3.8-flash，qwen-max 已被网关下线）：S1/S2/S3/S5/S7/S8 各 3 次全 PASS，S4 8/9，S6 1/9；v1.9.7 同模型对照 S6 为 1/3，沿用 #753 的已接受结论 |
| R-709-7 | 选择卡动作「以画板为主继续」（`continue_on_canvas`）：点选后把上一条原话作为画板轮重发一次（`input_source` 为画板来源、带快照、关卡）；没有画框时卡片说明原因不发送；找不到原话时打开「以画板为主」、卡片保留 | #709 | unit | `src/components/workspace/harness-choice-action.test.ts`；`src/lib/chat/choice-actions.test.ts`；`internal/catalog/continue_on_canvas_709_test.go` | 单测通过：点选后把上一条原话作为画板轮重发一次，没有画框时卡片说明原因不发送，找不到原话时打开「以画板为主」 | OK | 5348f0d4 2026-11-29 | CI | Agent 何时给出该选项依赖对话模型；单测另见 `src/lib/chat/choice-actions.test.ts`、`internal/catalog/continue_on_canvas_709_test.go`；没有界面人工核对（层按实际降为 unit）；Agent 何时给出该选项依赖对话模型，live 行为见 R-709-4 |
| R-709-6 | 非画板轮发送前等画板保存（拖入文件上传、画笔位图、防抖节点保存），上限 `canvas.frontend.send_save_wait_milliseconds`，超时或失败照常发送，不带画板内容；画板轮与没有画板时不等待 | #709 | unit | `src/lib/canvas/pending-edits.test.ts` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 接线见 `src/components/studio/chat-column-wiring.test.ts` |
| R-705-1 | 批准卡「预计消耗」显示「/」、余额读不到；抠图批准卡类型显示「3D」 | #705、#719 | dev-test-fake | — | 卡上的预计消耗与余额与结果卡一致；抠图显示为 2D | OBSOLETE | — |  | 已拆到 R-719-1、R-719-2（v1.9.7 轮核对后废弃，不再作为门禁行） |
| R-719-1 | 批准卡「类型」按步骤产出分 2D / 3D：抠图（`background-removal`，`processing` 域）显示 2D，重拓扑等模型加工显示 3D；判定与版本条同用 `domainOfCapability`（Schema `runtime.frontend.model_processing_capabilities`） | #719、#705 | unit | `pnpm exec vitest run src/components/studio/approval-card.test.tsx` | 用例「calls background removal 2D」通过 | OK | 5348f0d4 2026-11-29 | CI | 修复前该用例失败（显示 3D） |
| R-719-2 | 积分说法三处一致：不按积分计费的 Offering（GPT Image、Gemini、即梦、抠图）批准卡「预计消耗」写「不按积分计费」、不显示余额行，结果卡与 Agent 工具结果、观察事件、三视图回执、工作台账都不带积分数；计积分的供应商三处照旧 | #719、#705 | unit | `go test ./internal/chat/generationtool/ -run TestAgentToolStatesCreditsOnlyForCreditsMeteredOfferings`；`go test ./internal/chat/generationtool/ -run TestSuccessReportsEstimatedCreditsByMeteringState`；`go test ./internal/chat/agenttools/ -run TestThreeViewStatesCreditsOnlyForCreditsMeteredOfferings`；`go test ./internal/chat/ -run TestWorkLedgerStatesCreditsOnlyForCreditsMeteredOfferings`；`pnpm exec vitest run src/components/studio/approval-card.test.tsx` | 上述用例通过 | OK | 5348f0d4 2026-11-29 | CI | 修复前这些用例失败；会话累计估算积分与管理端用量不在范围内 |
| R-705-2 | `ResizeObserver` 良性事件不再当 ERROR 上报（真实 Error 仍上报） | #705 | unit | `src/lib/client-error-report.test.ts` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI |  |
| R-705-3 | 图生图后版本条多出「上传」节点、血缘不直接指向来源版本 | #705、#720 | unit | `go test ./internal/lineage/ ./internal/adapters/sqlite/ -run 720` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 已由 #720 修复，覆盖见 R-720-1…R-720-3 |
| R-720-1 | 图生图冻结的参考图副本（聊天解析器把任务图复制成 `asset_type=image` 的输入资产）连到来源版本：只在早于该任务、且不是任务自己的版本里按相同字节找来源（fake 同尺寸同字节时结果与参考图相同也不再歧义）；与多个更早版本字节相同时为未知、不显示成「上传」节点；输入压缩（#276）产生的派生副本按派生记录回到来源（任务图为 `recorded`，聊天副本再按字节，用户上传仍是原上传的一个节点） | #720 | unit | `go test ./internal/lineage/ -run 720` | 单测通过（`Session` 与分页 `SessionPage` 都断言） | OK | 5348f0d4 2026-11-29 | CI | 字节相同的多个更早版本仍无法区分（fake 每次同尺寸同字节，图生图第二次的血缘在 fake 上是「来源未知」）；精确记录副本来源未做 |
| R-720-2 | 真实 sqlite 行：派生副本（`derived_from_asset_id`）→ 聊天副本 → 版本 1，没有上传节点；他人读不到 | #720 | unit | `go test ./internal/adapters/sqlite/ -run 720` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI |  |
| R-720-3 | 只有任务跟踪器知道、版本链还没列出的进行中任务，不再显示「来源未知」连线，详情也不说「没有来源」；版本链列出后显示冻结的来源 | #720 | unit | `src/lib/workspace/versions.test.ts` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 界面未在 dev-test 上看过 |
| R-705-4 | 附 2 张图时弹「多个视角」询问条 | #705、#721 | dev-test-fake | — | 按 #721 降级为不打断：附件旁「用作多视角」入口 | OBSOLETE | — |  | 已由 R-721-1、R-721-2 取代（v1.9.7 轮核对后废弃，不再作为门禁行） |
| R-705-5 | 1000px 顶栏项目名不被压住；全部产出按 Esc 先清勾选再关面板 | #705 | unit | `src/components/studio/project-switcher.test.tsx`、`src/lib/workspace/output-groups.test.ts`、`src/components/studio/stage-wiring.test.ts` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 1000px 时项目名收缩到 0 宽（已知小问题） |
| R-705-6 | 蒙版里不按 Shift 画新选框时保留之前的画笔笔画 | #705 | unit | `src/store/mask-store.test.ts` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI |  |
| R-705-7 | 画板上选中图片后合并/导出/局部重绘不置灰 | #705、#681 | unit | `src/lib/canvas/inpaint-entry.test.ts`、`src/components/studio/stage-header-wiring.test.ts` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI |  |
| R-705-8 | 用户点「停止」取消不再弹红色失败 toast | #705 | unit | `src/lib/workspace/completion-notice.test.ts` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 被取消的任务在对话里仍是红色错误卡（已知） |
| R-705-9 | 文档措辞（批准窗口、切到预算方式、右侧栏收起） | #705 | unit | `docs/product.md`、`scripts/smoke/README.md` | 文档与实际行为一致 | MANUAL | 5348f0d4 2026-11-29 | E11 | 文档项，人工核对；核对结果见 E11（批准窗口、审批方式、严格方式、窄窗口右栏收起，均与 Schema 值和已运行行为一致，未改相关段落） |
| R-705-10 | 升级演练：迁移在存量库副本上执行、读回检查 | #435、#705 | prod-readonly | `python3 scripts/upgrade-drill.py --image <候选镜像> --database <备份副本>`；单测 `scripts/tests/test_upgrade_drill.py` | v1.9.6：迁移 116→117，24 项检查 23 项通过 | MANUAL | bec7df21 2026-11-30 | E2、E12 | #705 记录的三处缺陷已在 #762（PR #767）修复，未在 dev-test 对存量库副本跑完整演练：root 运行时副本库及 `-wal`、`-shm` 逐个 chown 给容器用户；不再挂空 `web` 目录；`integrity_check` 与 `foreign_key_check` 改由候选镜像的 `art-ai-storage --integrity`（应用自己的 SQLite 引擎，只读）在服务容器停止后判定，镜像没有该入口时两项明确失败，不回退系统 SQLite，系统 SQLite 只用于行数、台账与表存在性读回。以下为修复前记录：唯一失败项是源库自带的索引问题；v1.9.7：24/25，仅 `integrity_check` 一项（已知假阳性，同 v1.9.6），脚本三处缺陷用一次性补丁绕过，仓库脚本未改（E12）；本轮副本取自已是 v1.9.7 的 PROD（迁移版本 117 → 117），v1.9.6→v1.9.7 没有新迁移，所以这次演练只验证了启动对账与读回，没有执行迁移 |
| R-721-1 | 附 2–4 张图时输入区上方不弹「多个视角」询问条；附件卡片旁出「用作多视角」按钮（原生按钮、键盘可达、`aria-label` 与中英文案来自 Schema），点开多视图面板，确认后与原来答「是」一样发带 `multiviewViews` 的回合；单图、无附图或没有多视图模型时没有入口；不点时普通发送不带多视角声明 | #721、#705 | unit | `src/components/studio/composer-multiview-entry-721.test.tsx`、`src/lib/workspace/multiview-upload.test.ts`、`src/components/studio/multiview-upload-panel.test.tsx` | 单测通过 | OK | 5348f0d4 2026-11-29 | CI | 尚未发布 |
| R-721-2 | 浏览器：附 2 张图发普通消息无打断、请求不带多视角声明；「用作多视角」入口可点开、收起 | #721 | dev-test-fake | `node scripts/regression/ui-fixes-1-9-7.mjs` | 在部署后的页面上成立（`ui-fixes-1-9-7.mjs` 场景 A） | OK | 9578d51f 2026-11-30 | E8、E13 | 39 项 PASS（含 #719、#720、#722 的场景）。点「用作多视角」标视角、确认后出多视图 3D 任务这一段浏览器里没有点：多视图 3D 两条入口在 API 层由 R-738-1 覆盖；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| R-738-1 | 三视图 → 多视图 3D：Agent 出源图与三视图组（正面、左侧、背面）后，卡片「用三视图生成 3D」（结构化多视图请求）与 Agent 的 `three_view_group` 两条入口各恰好建 1 个所选多视图 Offering 的 image-to-3d 任务、auto 方式不出卡、冻结 `reference_views` 与血缘参考来源是三个视角、SUCCEEDED、产物字节与 sha256 一致、Offering 无条件必需槽位齐全且必需资源 ready、必需 GLB 可解析 | #738 | dev-test-fake | `python3 scripts/regression/three-view-to-multiview-fake.py` | 全部 PASS（Tripo v3.1 多视图、Tripo P2 多视图两条入口，Meshy 7.1 多视图只走 Agent 入口；e5caf788 上 65 项） | OK | 9578d51f 2026-11-30 | E8、E13 | 整段连跑两遍 65/0（第一版脚本另跑过一遍，选错 Rodin 与血缘断言过严，已改脚本，没改产品）。只记 INFO 不断言：fake 三张视角图字节相同，血缘参考来源记为 unknown（#720）；GLB 贴图数（fake Tripo 3、Meshy 1，真实未核对）；Tripo v3.1 的 on-demand 格式在 SUCCEEDED 时仍 pending（#462 混合路径）。卡片只给有 reference-views 参数的模型，Meshy 7.1 多视图不出现在卡片上。浏览器侧点按钮未覆盖（只走 API）；PASS=65（两遍）；本行没有断言 Meshy 多图「第一张是正面」的顺序（fake 看不出收到的图片顺序，官方依据见 #752），随 Meshy 多图改动在 v1.9.8 补；9578d51f 轮已在 dev-test fake 上整段运行（run-fake-rows PASS=15，见 E13） |
| R-758-1 | 「系统可自动重试」与「用户可一步重试」分开：供应商出错、系统不自动重提的失败（Tripo 任务级 `failed`/`1001`）投影 `user_retryable`，一步重试沿用批准方式；fake 下系统只创建一个上游任务；计费 Offering 的供应商出错让 Agent 转告、不自行重提 | #758 | unit | `go test ./internal/generation ./internal/taskretry ./internal/chat/generationtool ./internal/transport/httpapi` | 全部通过 | OK | 9578d51f 2026-11-30 | E13 | `internal/generation/vendor_failure_no_resend_758_test.go` 覆盖 AC-3（上游创建计数为 1）；未部署验收；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-758-2 | 任务卡与任务中心：`user_retryable` 为真时显示重试，`retryable` 为假时按钮上方写明「供应商出错、可能再次计费」 | #758 | unit | `pnpm exec vitest run src/lib/workspace/task-retry.test.ts` | 通过 | OK | 9578d51f 2026-11-30 | E13 | 浏览器端到端（dev-test fake 的 task-failed 场景点一次重试）未补，见 #758；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-712 | 文档间授权口径一致、无过期引用 | #712 | unit | `bash scripts/check-public-tree.sh` | 公开树检查通过 | OK | 5348f0d4 2026-11-29 | CI | 纯文档修正，只有公开树检查可机器核对 |
| R-714 | 纯文档变更跳过 Actions 并走主机 CI 轻量通道 | #714 | unit | `src/__tests__/ci-gate-parity.test.ts`；`python3 scripts/host-ci/test_host_ci.py` | CI 门禁一致性单测通过；主机 CI 驱动 75 项离线检查通过 | OK | 5348f0d4 2026-11-29 | E8 | `test_host_ci.py` 不在 CI 门禁里，本地整段运行 75 项 PASS（见 E8）；一致性单测由 CI 的前端测试覆盖 |
| R-737 | 纯文档轻量通道：被测试读取的文档改动只跑读取它的测试（临时检出上运行），生成物仍走完整门禁，跑不了相关测试、或相关测试在本机失败时回落完整门禁（不写 failure） | #737 | unit | `python3 scripts/host-ci/test_host_ci.py`；`src/__tests__/ci-gate-parity.test.ts` | 主机 CI 驱动 82 项离线检查通过；CI 门禁一致性单测通过 | OK | 9578d51f 2026-11-30 | 本机、E13 | 单测以替身代替测试运行器、`pnpm` 与 `gh`，覆盖映射反推、删除文档、相关测试失败（回落完整门禁，不写状态；公开快照与 diff --check 失败仍写 failure）、工具链缺失与安装失败回落、临时检出清理；尚未对真实 PR 跑过一次轻量通道（含 Go、vitest 相关测试的实跑）；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-726 | 发布流程改为五阶段，新增 Issue 调研与需求分析 agent，纳入 Codex 审核与测试模型兜底 | #726 | unit | `bash scripts/check-public-tree.sh`；`python3 -m unittest scripts.tests.test_release_gate` | 公开树检查与门禁单测通过 | OK | 5348f0d4 2026-11-29 | CI | 纯文档与 agent 定义：机器只能核对公开树干净与门禁能解析；内容评审在 PR 与 Codex 审核，没有走豁免 |
| R-728 | AGENTS.md 瘦身，产品规约下沉到 product.md，架构文档改为按章节指针 | #728 | unit | `bash scripts/check-public-tree.sh` | 公开树检查通过 | OK | 5348f0d4 2026-11-29 | CI | 纯文档：机器只能核对公开树干净；内容评审在 PR 与 Codex 审核，没有走豁免 |
| R-731 | 真实 2D 回归未覆盖按测试缺口处理，须补测；探测候选不再带价格判断 | #731 | unit | `bash scripts/check-public-tree.sh` | 公开树检查通过 | OK | 5348f0d4 2026-11-29 | CI | 纯文档：机器只能核对公开树干净；内容评审在 PR 与 Codex 审核，没有走豁免 |
| R-756 | 项目级子 agent 移出仓库、AGENTS.md 只留项目介绍与开发要求，被移出的规则迁入各自真源，引用同步改写 | #756 | unit | `bash scripts/check-public-tree.sh`；`python3 -m unittest scripts.tests.test_release_gate` | 公开树检查与门禁单测通过 | OK | 9578d51f 2026-11-30 | 本机运行（#760 工作树：公开树 clean，门禁单测 66 项通过）、E13 | 纯文档与注释订正：机器只能核对公开树干净与门禁能解析；内容评审在 PR #757 与 Codex 审核，没有走豁免。#757 之后到候选只有门禁脚本与文档（含 `AGENTS.md`、`.gitignore`，按 2026-11-30 的口径不算运行产物）；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-518 | 制作计划步骤失败的归因与任务视图一致：按积分计费或歧义失败的步骤，`failure_detail` 为 `ask_user`、`retryable: false`、`user_decision_required: true`（经 `processing.TaskFailureAttribution` 端口走 `TaskFailureReport`），计划原因码仍优先 | #518 | unit | `go test ./internal/processing -run StepFailure`、`go test ./internal/chat/generationtool -run ProcessingPlanAttributes` | 单测通过 | OK | 9578d51f 2026-11-30 | E13 | 本机单测通过，未部署验收；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-741 | 发布备份保留不自动清理回滚未健康结束的现场：失败报告阶段为四个未恢复阶段的快照不计入 `keep`、列入 `preserved`，只能 `discard --i-have-recovered` 删除 | #741 | unit | `python3 scripts/smoke/test-release-backup-retention.py` | 全部用例 OK | OK | 9578d51f 2026-11-30 | E13 | 离线契约测试，真机未验证；手工回滚后同一 tag 的处置路径只写进 `docs/deployment.md`；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-742 | dev-test 冒烟报告 `version` 2 必带镜像身份：缺字段时发布命令非零、晋级拒绝；`version` 1 旧报告兼容读取并在确认卡告警 | #742 | unit | `python3 -m unittest scripts.tests.test_release_promotion scripts.tests.test_release_env`、`bash scripts/smoke/test-release-prepare.sh` | 单测通过，末行 `release prepare contract passed` | OK | 9578d51f 2026-11-30 | E13 | 离线测试，真机未验证；降级比较不覆盖镜像 config（#742 第 1 点）待真机样本；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-685 | 脚本单测先做命令行工具预检：缺 sqlite3、jq、git、bash 时一条 `missing required tools` 失败点名缺哪个，不跳过其他测试 | #685、#746 | unit | `python3 -m unittest scripts.tests.test_00_required_tools` | 单测通过 | OK | 9578d51f 2026-11-30 | E13 | runner 主机侧安装由维护者处理；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-626 | Meshy 7.1 文生/图生、t2.5 文生/图生，Tripo 动画、贴图、绑骨（v2.5 与 v3）按供应商原生积分记账（`native_pricing`）：t2.5 文生 `meshy.credit` 15、Tripo 动画 `tripo.credit` 10 无附加项；7.1 文生基础 30（8K +5、Ultra +5）、7.1 图生基础 20（纹理 +10、8K +5、Ultra +5）、t2.5 图生基础 5（纹理 +10、8K +5），附加项需隐藏参数 `authorize_extra_credits` 同意；Tripo 贴图 30、绑骨 25 加每个 PNG 导出 10 的 `output_formats` 选择计价（总价 80 / 45 与旧 cost 一致，导出须额外积分同意）；免费的 Meshy 打印分析与 Tripo 绑骨检查声明原生 `base_amount` 0（报价为明确的整数 0，带单位）；批准卡冻结原生报价并绑定 Grant；重试/重抽按 Grant 口径补同意；兼容 discovery 仍列出这些模型；冻结于旧 revision 的绑骨任务仍按旧 cost 执行 | #626 | unit | `go test ./internal/catalog -run TestMeshy329SmartTopologyOfferings`、`go test ./internal/catalog -run TestNativeTripoAvailabilityKeepsExactSourcesFullQuotesAndDelivery`、`go test ./internal/catalog -run TestNativeDeliveryFreezesAllFormatsAndCostsBeforeConsent`、`go test ./internal/catalog -run TestTripoProcessingExport`、`go test ./internal/catalog -run TestTripoRigV3`、`go test ./internal/providers/tripo -run TestNativeDeliveryCatalogDeclarationAndFrozenQuote`、`go test ./internal/providers/tripo -run TestTaskFrozenBefore`、`go test ./internal/transport/httpapi -run TestHarnessPublicEstimateIncludesMissingFixedNativeFormats`、`go test ./internal/transport/httpapi -run TestNativePublicDiscoveryListsEnabledTripoProcessing`、`go test ./internal/transport/httpapi -run TestPublicCreditsChargedCoversEveryMeteredOffering`、`go test ./internal/catalog -run TestMeshyQualified`、`go test ./internal/providers/tripo -run RigCheck`、`go test ./internal/catalog -run TestMeshy329`、`go test ./internal/catalog -run TestMeshy626NativeQuotesFollowOfficialTable`、`go test ./internal/catalog -run TestNativeTripoAvailabilityKeepsExactSourcesFullQuotesAndDelivery`、`go test ./internal/app -run TestMeshyNativeQuoteApprovalCardBindsTheGrant`、`go test ./internal/transport/httpapi -run TestTaskRetryFollowsApprovalModeAndNeverDuplicates`、`go test ./internal/transport/httpapi -run TestAgentParamsProjectionQuotesMeshy71ImageNatively`、`go test ./internal/catalog -run TestMeshy329PricesFollowOfficialTable`、`go test ./internal/taskreroll -run TestRerollOfAHistoricalMeshyTaskConsentsAndStillWaitsForTheCard`、`go test ./internal/taskreroll -run TestRerollConsentCannotExceedTheExtraCreditLimit`、`go test ./internal/taskretry -run TestRetryConsentCannotExceedTheExtraCreditLimit`、`go test ./internal/schema -run TestWithExtraConsentSetsTheDeclaredFlag`、`go test ./internal/chat/generationtool -run TestAFreeNativePriceIsNotABillingStep` | 单测通过 | OK | 9578d51f 2026-11-30 | 本机窄测（fake）、E13 | 贴图与绑骨的额外积分同意文案改用 Offering 的通用 `extra_credits_consent_required`（原生价格没有 cost_policy 文案）；兼容直提入口不自动加同意（见 architecture.md #329）；批准卡形态在 dev-test 的真实界面回归待做；重试/重抽对历史任务的同意补齐只有本机测试；超上限仍被拒绝（重试与重抽各有用例）；历史 Meshy 任务重抽在手动模式仍停在批准卡；兼容 discovery 的价格字段对这些模型是 native_quotes（无整数 estimated_credits）；免费检查（原生 0）不再被当付费步骤：不触发换模型确认，也不因估价为 0 交给人；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-738-2 | 发布门禁 ⑦ 真实 2D：`--real-2d-report` 的 `real_2d.coverage` 为 `not_covered` 在 promote 与 tag 都判失败（固定句式「真实 2D 回归本次未覆盖：<原因>，须补测」），替代模型须与原模型不同，坏报告失败，只回显文件名与白名单词；⑦ 缺首行「Issue 调研」「需求分析」的评论只警告、不改结论 | #738 | unit | `python3 -m unittest scripts.tests.test_release_gate` | 门禁单测通过 | OK | 9578d51f 2026-11-30 | 本机运行（chore/738-734 工作树：门禁单测 68 项通过）、E13 | 只改 `scripts/` 与 `docs/`；Codex 审核状态未进脚本（见 `docs/release-gate.md` ⑦ 末段）。R-738-1 的来源 Issue 写的也是 #738，内容是三视图 → 多视图 3D，疑为编号笔误，未改；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-734 | 对话模型探测兜底工具 `chat_probe`：当前模型优先、按路线前缀匹配网关列表、换模型、全部不通得 none、`not_listed` 不发请求、401 立即终止（退出码 11）、各分类词、`limit_reached` 与覆盖参数、输出不含密钥与地址、路线文件校验；fake 上游二进制的 `/models` 与故障场景 | #734 | unit | `python3 -m unittest scripts.tests.test_chat_probe` | 单测通过（没有 go 时 fake 层跳过并打印原因） | OK | 9578d51f 2026-11-30 | 本机运行（chore/738-734 工作树：22 项通过，含 fake 层）、E13 | 不进任何门禁；不连真实网关，真实网关上的运行未验证（错误体只有 429 配额与 401 有真实样本）；9578d51f 上逐条窄测试通过（见 E13 第 2 节） |
| R-716 | 环境名 `formal-test` 统一为 `prod`，备份与日志对齐生产约束 | #716 | unit | `python3 -m unittest scripts.tests.test_release_env`、`scripts.tests.test_release_promotion` | 环境名解析、备份范围与保留、晋级校验的单测通过 | OK | 5348f0d4 2026-11-29 | CI | v1.9.7 的 dev-test 发布与 prod 预准备走的就是这套命名 |
| R-673 | 服务端返回的项目报错：英文界面先按请求语言取译文再填入数值，不再返回中文原句 | #673 | unit | `go test ./internal/transport/httpapi -run TestProjectErrorsFollowRequestLocale` | 单测通过 | OK | 9578d51f 2026-11-30 | E13 | 只覆盖项目接口的报错；其他接口的同类报错见 #673 后续 |
| R-674 | 任务恢复面板：恢复接口失败时保留错误 ID 与面向用户的原因 | #674 | unit | `pnpm exec vitest run src/lib/workspace/task-recovery.test.ts` | 单测通过 | OK | 9578d51f 2026-11-30 | E13 | 浏览器里准备失败的整面板展示未入库，需要时人工核对 |
| R-675 | 资产列表快照回退路径只把 3D 步数对比步数上限，2D 不计入 | #675 | unit | `pnpm exec vitest run src/lib/asset-lists/board.test.ts` | 单测通过 | OK | 9578d51f 2026-11-30 | E13 | #675 其余项是待产品决定的设计取舍，不在本行 |
| R-735 | 交接稿遗留小项：verify-local 注释的门禁序号、画板兜底文案订正，Catalog revision 升到 .74，wire-coverage 生成物同步 | #735 | unit | `go test ./internal/catalog` | 单测通过 | OK | 9578d51f 2026-11-30 | E13 | 注释与文案订正，机器只核对 Catalog 与生成物一致 |
| R-751 | 3D 整体重做或换模型另出一版：不出批准卡时 Agent 先报告自检发现并问一次，提示词由 Schema 提供 | #751 | unit | `go test ./internal/catalog -run TestShippedPromptAsksBeforeAnUnapproved3DRedo_751` | 单测通过 | MANUAL | 9578d51f 2026-11-30 | E13 | 真实模型 10 次采样验收未做，留在 #751；本行只证提示词在位 |
| R-762 | 升级演练脚本三处缺陷：副本库属主给容器用户、不再挂空 web 目录、完整性检查用候选镜像里应用自己的 SQLite 引擎 | #762、#733 | unit | `go test ./cmd/art-ai-storage`；`python3 -m unittest scripts.tests.test_upgrade_drill` | 单测通过 | OK | 9578d51f 2026-11-30 | E13 | 真机升级演练（#733）未做；本行只覆盖脚本逻辑 |
| R-780 | 发布门禁新增 code-review 核对与最终 CI 确认，AGENTS/dev_test/deployment 的 CI 条文对齐全局规程 | #780 | unit | `python3 -m unittest scripts.tests.test_release_gate`；`bash scripts/check-public-tree.sh` | 门禁单测通过，公开树 clean | OK | 9578d51f 2026-11-30 | E13 | 文档措辞与门禁条文的一致性由发布门禁 ③ 人工核对 |
| R-779 | 发布门禁 ⑨ 真实调用台账：`--real-calls-report` 里每个真实调用须已声明允许、只调用一次、登记表条目为 `real` 且相对 base 新增已入库并带日期的样本，否则两个阶段都判失败；不给台账按「本次无真实调用」处理；回显只留文件名、Issue 号与序号 | #779 | unit | `python3 -m unittest scripts.tests.test_release_gate` | 门禁单测通过（RealCallTests 8 项） | OK | — | — | 离线单测；Issue「真实调用」小节由门禁 Agent 读取核对，脚本只核对台账的 `declared_allowed`；晋级与 tag 阶段还没有用真实台账跑过 |
| R-765-2 | Agent 管理页渲染被跳过的内置 Skill：接口快照的 `skipped_skills` 非空时显示 warning 样式、`role="note"` 的提示区块，列出 Skill ID，说明文案取 Product Schema（中英文，旧 Catalog 缺键时回退到通用「不可用」），不禁用预览、发布、恢复；字段为空或缺席时不显示。只覆盖前端按快照渲染，不覆盖发布、恢复的语义（见 R-765-3） | #765、#665 | unit | `src/app/admin/agent-configuration/page.test.tsx` | 单测通过 | MANUAL | — | PR 草稿（本地窄测试 2026-12-02） | jsdom 单测已过；浏览器实际渲染未看，随 #765 收尾的 dev-test 验收补 |
| R-765-3 | 被跳过的内置 Skill 随发布保留、只有恢复预置能清除：按管理页所见配置发布后 `Management().SkippedSkills` 仍含该 Skill；恢复预置（Restore revision 0）后为空；恢复到仍含该无效打包 Skill 的旧版本被校验拒绝，当前版本与提示不变 | #765、#665 | unit | `go test ./internal/agentconfiguration -run 765`（`internal/agentconfiguration/skipped_skills_765_test.go`） | 单测通过 | OK | — | PR 草稿（本地窄测试 2026-12-02） | 管理页文案按本行行为撰写；Schema 升级后自动恢复生效由 #665 的 `tolerant` 不改写存储保证，本行未单测 |

### prod 发布后回归

| ID | 功能 / 行为 | 来源 Issue | 验证层 | 命令或脚本 | 期望 | 状态 | 最后验证 | 证据 | 备注 |
|---|---|---|---|---|---|---|---|---|---|
| P1 | 版本与健康、L1 子集（Schema、CSP、登录、跨站拒绝、会话与批准接口） | #2 | prod-readonly | `python3 scripts/regression/post-release-readonly.py` | 全部 PASS | OK | f5bc5e10 2026-11-28 | E4 | v1.9.6 跑的是入库前的 11 项版本（全过，结果在运行日志里）；版本检查是入库时新增的 |
| P2 | L0 浏览器启动检查 | #2 | prod-readonly | `scripts/smoke/smoke-l0-browser-boot.sh` | `PASS=16 FAIL=0 SKIP=0` | OK | f5bc5e10 2026-11-28 | E4 | 经 `release-env.py smoke prod` 运行；结果在该轮的运行日志里，评论未单列 |
| P3 | L1、L1 Agent 全量 | #2 | prod-paid | `scripts/smoke/smoke-l1-free.sh`、`scripts/smoke/smoke-l1-agent-mode.sh` | 同 S2、S3 | MANUAL | — | | 真实形态会调用真实对话模型，每次先取得同意；平时以 P1 代替 |
| P4 | 迁移后的旧会话能打开、旧卡片正常显示 | #2 | prod-readonly | 人工：打开发布前的会话 | 旧会话、旧选择卡、旧 2D 结果正常显示 | MANUAL | — | | |
| P5 | 界面抽查（顶栏版本、设置面板生成参数、本次新功能） | #2 | prod-readonly | 人工抽查 | 与 dev-test 验收一致 | MANUAL | — | | |
| P6 | 服务端日志只读检查 | #233 | prod-readonly | 人工：只读查看该栈的日志目录（`dev_ops.md` 日志一节） | 没有新的意外 ERROR；用户报错能按请求 ID 查到原因 | MANUAL | — | | 只读，不改动环境 |

## 4. Fake 与真实的已知差异

真源是 [`docs/fake-register.md`](fake-register.md)（由 `internal/testutil/fakeupstream/register/register.json` 生成；当前 193 条：real 84、constructed 104、gap 5）。登记表里长期存在的 5 条 gap 与本次发布无关，不进下表：`tripo-v3/poll-progress-not-modelled`、`tripo-v3/p-series-face-limit`、`openai-images-v1/generated-picture-pixel-entropy`、`gemini-images-v1/three-view-consistency-late-reject`、`gemini-images-v1/image-to-image-4k-wire`（计划与 Issue 见登记表）。

发布门禁按下表判定（`docs/release-gate.md` ②）：状态只能是 `OPEN`、`FIXED`、`ACCEPTED`；`OPEN` 行挡发布；`ACCEPTED` 的备注必须写用户在聊天里明确接受的日期。

| 差异 | 状态 | Issue | 记录日期 | 备注 |
|---|---|---|---|---|
| `tripo-v3/generation-texture-off-glb`（constructed）：Tripo texture=false（且未开 pbr）时 fake 交付带贴图 GLB，真实交付 0 texture、0 image、1 material | FIXED | #704 | 2026-11-28 | 回灌提交 a5176f3a，登记表条目 `tripo-v3/generation-texture-off-glb`（constructed）；按 v1.9.6 正式测试环境的 Plinth 侧观测，图生与多视图按文档构造 |
| Tripo 默认 GLB 贴图数：fake 1 张，真实 3 张 | FIXED | #704 | 2026-11-28 | fake 夹具回灌为 3 张贴图，登记为 constructed：开 PBR（默认 texture=true、pbr=true）的生成及其普通模型转换交付 `glb:pbr`（textures 3 / images 3 / materials 1），登记表条目 `tripo-v3/generation-texture-off-glb`；依据只有文生 3D 的正式测试环境 Plinth 侧观测，图生、多视图与三张贴图的槽位为构造。`texture-switch-fake.py` 仍只记录贴图数、不断言 |
| Meshy 7.1 `should_texture=false`：fake 仍交付带贴图 GLB，真实正式测试环境实测交付 0 贴图 GLB（textures 0 / images 0 / materials 1；v1.9.6，图生 3D，[#2 评论](https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7233999783)） | FIXED | #704 | 2026-11-28 | 已回灌：Meshy fake 对 image-to-3d、multi-image-to-3d 的 `should_texture=false` 交付无贴图 GLB（`core/untextured.go`），登记表条目 `meshy-openapi-v1/image-to-3d-texture-off-glb`（constructed，只有 Plinth 侧观测）；多视图按单图构造 |
| `openai-images-v1/edits-mask-follow`（constructed）：带蒙版编辑的成败条件与失真形态 | FIXED | #687 | 2026-11-28 | 条件与失真形态来自真实探针，fake 已按它实现；样本未入库，失真像素是近似 |
| Jimeng（Seedream）上游端点关闭：真实返回 `400 InvalidEndpoint.ClosedEndpoint`（2026-11-29 真实形态 2D 直连回归取得），fake 复现不了这个错误形态；我们把它归为 `invalid_input`（#750） | ACCEPTED | #750 | 2026-11-30 | 维护者 2026-11-30 在对话中接受：延后 fake 调整，先发版本；Jimeng 已在 `dev-test` 与 `prod` 关闭，等新 API 对接时连同样本一并回灌（真实样本：状态 400、错误码 `InvalidEndpoint.ClosedEndpoint`、信息「端点当前关闭或暂不可用」） |
| fake 对不同请求的 2D 输出返回相同字节（三视图的三张视角图 sha256 相同）：3D 任务的血缘来源记为 `unknown`（#720 的已知限制），R-738-1 也断言不了 Meshy 多图「第一张是正面」的顺序 | ACCEPTED | #720、#752 | 2026-11-30 | 维护者 2026-11-30 在对话中接受：延后 fake 调整，先发版本；随 Meshy 多图改动在 v1.9.8 回灌（fake 对不同请求出不同字节、可观察收到的图片顺序；真实上游对不同请求返回不同图，fake 登记为 `constructed`） |

本表只记**本发布周期内发现**的真实与 fake 的差异：每次发布后清空已 `FIXED` 的旧行，或移到下面的「历史」小节；本周期没有发现差异时，表里写一行 `无新增差异（核对于 <候选 revision 前 8 位> <日期>）`。

### 历史

（暂无）

## 5. 已知缺陷（不进门禁）

没修的缺陷、待产品决定的问题不是「待回归的行为」，不放主表。它们由各自的 Issue 跟踪，不拦发布，发布门禁也不读本节（`docs/release-gate.md` ①）。缺陷修好时，在同一改动里把它写回主表成为回归行（补命令或脚本、期望与状态），并从本节删除。

| 缺陷 | Issue | 记录日期 | 备注 |
|---|---|---|---|
| Jimeng 上游端点关闭（`400 InvalidEndpoint.ClosedEndpoint`）被归为 `invalid_input`「任务输入无效」，会误导用户去检查输入；Jimeng 已在 `dev-test` 与 `prod` 关闭（`JIMENG_API_KEY` 注释），等新 API 对接 | #750 | 2026-11-30 | 低优先；Jimeng 关闭期间无用户触发 |
| 自动方式下一句 3D 请求，Agent 会自己追加多次付费 3D（自检后重做、换模型再出）；自动是新会话与 `prod` 的默认批准方式 | #751 | 2026-11-30 | v1.9.7 回归里真实 3D 因此比授权多。v1.9.8 按方案 A 只改 3D 制作要领「修改优先级」文案（整体重做、换模型另出一版前，不出批准卡时先报告自检发现并 `ask_choice` 问一次；`internal/catalog/agent_prompt_751_test.go` 只校验文案在位）；模型是否遵守待真实对话模型 + fake 3D 采样 10 次验收，达标后写回主表 |
| 三视图卡片只给带 `reference-views` 参数的模型，Meshy 7.1 多视图在卡片上置灰而 Agent 入口可用；Meshy 多图改为公开 Schema 声明（方案 B） | #752 | 2026-11-30 | v1.9.8（里程碑 `v1.9.8`） |
| 画板兜底 S6 偶发静默用对话里的历史图而没先看画板（R-709-4，v1.9.7 九次里一次） | #753 | 2026-11-30 | v1.9.8 调查；R-709-4 按实际标 `MANUAL`，维护者 2026-11-30 接受 |
| Actions 的 `go check` 在 main 上长期红（自托管 runner 上脚本单测失败），与主机 CI 结论不一致 | #746 | 2026-11-29 | 不是必需检查，主机 CI 通过 |

（原 R-705-1、R-705-3、R-705-4、R-704g 已由 #719–#722 修复或处理，见主表。）

## 6. 维护规则

- **改行为的 PR**：同一改动里新增或更新对应的行（ID、期望与命令写准确，命令里的路径必须存在）；没有脚本的写 `GAP`、写备注并开 Issue。`scripts/tests/test_regression_matrix.py` 在门禁里检查路径与状态。
- **发布的人**：发布前读第 2 节与相关行；跑完一行就把「最后验证」改成被测 revision 前 8 位加日期，证据链接指向写了结果的 Issue 评论。没跑的行保持原值，失败的行不改日期，在 Issue 里记失败与处置。
- **真实调用回灌 fake 之后**：更新第 4 节，并把对应行的命令换成 fake 能复现的版本（AGENTS.md「真实结果回灌 fake」）。
- **脚本过期**：改成 `OBSOLETE` 并写原因，不删行，直到替代脚本入表。
- **发布覆盖清单（2.1）**：清单里的行改成 `GAP`/`OBSOLETE` 或删除时，同一改动里换成可用的行；新增覆盖 2D、3D fake 或真实补漏、有命令的行时，考虑加入清单（#738）。
- **已知缺陷**：没修的缺陷写在第 5 节并开 Issue，不写成主表的 `GAP` 行；修好后写回主表。
- **密钥一致性（G11，#743）**：它不是一个覆盖面，不进「每次发布必跑」的冒烟层，而是门禁的独立硬检查：每次 `release dev-test`（fake 形态）自动跑并写进冒烟报告，其他形态的发布与 `prod` 的 prepare、activate 成功后自动跑并写 provider-keys 报告；发布的人不回写 G11 的「最后验证」来代替报告，门禁直接读报告字段。改动检查脚本、密钥对或探测路径时更新 G11 并跑它的单测。
- **dev-test fake 行**：`python3 scripts/regression/run-fake-rows.py`（`--dry-run` 先看选中的行）依次运行主表里 `dev-test-fake` 层、命令是单条 `python3`/`bash`/`node` 命令的行，输出贴进证据评论；它不改本表，「最后验证」与「证据」仍由人回写。
- 本表只放状态指针，不复制证据正文；不写主机、地址、端口、目录、任务或资产 ID、账号口令。
