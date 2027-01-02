# 发布门禁

发布门禁是晋级 `prod` 之前必须通过的一道检查（#707）。它不替代测试，只核对测试与验收是否真的做完、做对了版本、留了证据：回归测试覆盖本次全部修改点，fake 与真实上游的差异已回灌或经用户明确接受，验收证据齐全。

门禁由两部分组成：

- `scripts/release-gate.py`：读本地 git 做确定性检查（下面的 ①（含升级演练的迁移目录核对）、①b、②、⑤、⑦、⑨ 与 ⑩），另给出不拦截的警告（⑧），输出 `PASS`/`FAIL` 与原因，退出码 0/1，用法错误 2。git 之外它只读四样东西：单元行以 `CI` 为证据时，该行 revision 的 CI 结果（提交状态 `host-ci/gates` 与 `ci.yml` 手动运行记录，只读 `gh api`，见 ①）；调用方给出的机器报告文件（`--smoke-report`、`--prod-key-report`，见 ⑤；`--real-2d-report`，见 ⑦；`--real-calls-report`，见 ⑨）；本次修改点 Issue 的正文与评论（只读 `gh api`，见 ⑧）；以及本次发布范围内每个已合并 PR 的 head 与评论（只读 `gh api`，见 ⑩）。它自己不登录任何主机。
- 门禁 Agent（全局子 agent，不随仓库提供）：先读本文件，再跑脚本，然后用只读的 `gh` 核对脚本判断不了的证据（③），给出逐项结论；通过时输出回执 JSON。

任一项不通过，整次门禁就是 `FAIL`，没有「基本通过」。

## 谁在何时运行

| 时机 | 运行者 | 范围 |
|---|---|---|
| 晋级 `prod` 前：`docs/deployment.md` 五阶段的阶段 3 收尾、进入阶段 4 之前（`dev-test` 发布、L0/L1/L1 Agent 与本次相关回归都做完之后） | 主会话调用门禁 Agent，`--phase promote` | ①①b②③⑤⑥⑦⑧⑨⑩（①、①b 中 `prod-` 层的行、③ 中「晋级后回归」与 ⑤ 中 `prod` 报告除外） |
| 打 tag、发 GitHub Release 前：阶段 5 打 tag 之前（`prod` 人工 Review 与晋级后回归做完之后） | 主会话再次调用门禁 Agent，`--phase tag` | ①①b②③⑤⑥⑦⑧⑨⑩ 全部 |

两次都对同一个候选 revision、以上一个 tag 为 `--base` 运行（其间只有不改运行产物的回填提交让 `main` 前移时，`--head` 取前移后的 HEAD，见 ⑥ 第 6 条与 ⑤ 第 6 条），只是阶段不同（不写 `--phase` 时按 `tag`，即全部要求）：

```sh
# 主会话先取机器报告（只读），交给门禁 Agent；--revision 填环境上激活时的 revision
python3 scripts/release-env.py report dev-test --revision <激活时的完整 SHA> --kind smoke >smoke.json
python3 scripts/release-env.py report prod --revision <激活时的完整 SHA> --kind provider-keys >prod-keys.json   # 打 tag 前
# 晋级 prod 前（阶段 3 收尾、进入阶段 4 之前）
python3 scripts/release-gate.py --base <上一个 tag> --head <候选完整 SHA> --phase promote --smoke-report smoke.json --json
# 打 tag、发 GitHub Release 前（阶段 5 打 tag 之前）
python3 scripts/release-gate.py --base <上一个 tag> --head <候选完整 SHA> --phase tag --smoke-report smoke.json \
  --prod-key-report prod-keys.json --json
```

报告按环境上激活时的 revision 命名：没有回填时它就是候选；回填使 `main` 前移之后（⑥ 第 6 条的 A 与 B），候选是 B、报告仍以 A 命名，⑤ 第 6 条核对它是候选的祖先且此后没有运行产物变化，所以示例里 `--revision` 不能照抄 `--head`。

`--json` 输出里的 `phase` 记录本次是哪个阶段；去掉 `--json` 得到可读文本。进过第二轮真实 2D 时，两个阶段都再加 `--real-2d-report <文件>`（⑦）；本次发布涉及真实上游调用时，两个阶段都再加 `--real-calls-report <文件>`（⑨）。⑩ 不需要给文件，两个阶段都自动核对。

脚本默认读取候选 revision 里的 `docs/regression-matrix.md` 与本文件（`git show <head>:<path>`），所以表和规则都必须已经提交进候选 revision。`--matrix`、`--rules` 只用于对照草稿，不能作为门禁结论的依据。

## 修改点

修改点按 `--base..--head` 的提交计算：

- 非合并提交的 `Issue: #N` 行（`Issues:` 同样识别，一行可写多个 `#N`）引用的每个 Issue；
- 带 `Issue: #N` 行的两个父提交的合并提交：只算它**自己**改的文件（`git log --cc` 列出的冲突解决、生成物重生成等，不含并入的内容），再加它**丢弃**的改动：某个父提交相对两父提交的合并基点改了的文件，合并结果却与另一个父提交完全相同（整体采用一侧解决冲突、`-X ours`、检出某一侧的副本），`--cc` 不列这些文件，脚本用 `git diff --no-renames --name-only` 对合并基点与两个父提交逐一比对后补进来（运行产物的删除或撤销因此不再被藏住）；合并结果与 git 自己合并（`git merge-tree --write-tree`）得到的同一文件相同时不算丢弃（另一个父提交已经含有这处改动，如 cherry-pick、先合过同一批改动的分支、多个合并基点），但 git 自己合并报冲突的文件不排除（二进制、修改/删除冲突时它的结果里放的是第一个父提交的副本，不是合并），git 自己合并不了（版本过旧、无共同历史、对象库不可写：`git merge-tree --write-tree` 会把合并结果写入对象库）时候选全部保留；这些文件归入它名下的 Issue，没有自己改动也没有丢弃改动的干净合并不产生修改点（#875）。不带 `Issue:` 行的合并提交自己改的文件目前不归入任何修改点，也不算「没有 Issue 引用的提交」（已知缺口，是否按后者处理待定，见 #875）；
- 每个合并的 PR（提交标题 `Merge pull request #N …`）所关联的 Issue：该 PR 分支上提交的 `Issue:` 行，以及合并提交正文里的 `Closes/Fixes/Resolves #N`。一个 Issue 都没关联的 PR，本身作为修改点 `#N`；
- 改动到的 fake/Provider/Catalog 区域：`internal/testutil/fakeupstream/`、`internal/providers/`、`internal/catalog/default_catalog.json`（Offering 与参数）。区域不单独要求回归表行，而是触发检查 ②。

没有 `Issue:` 行的非合并提交直接判 `FAIL`：无法追溯的改动不能证明被回归覆盖。唯一的例外是下面「已知无 Issue 引用的提交」表里按完整 SHA 列出、经用户同意的历史提交。

## ① 回归覆盖 100% 修改点

通过标准（脚本判断）：

1. 候选 revision 里存在 `docs/regression-matrix.md`，且有主表（列：`ID`｜`功能 / 行为`｜`来源 Issue`｜`验证层`｜`命令或脚本`｜`期望`｜`状态`｜`最后验证`｜`证据`）。主表是「3. 主表」一节下按小节拆开的**全部**表（表头含 `ID`、`来源 Issue`、`状态`、`最后验证`），逐行读取；`来源 Issue` 里用 `,` 或 `、` 分隔的每个 `#N` 都算。回归表「5. 已知缺陷（不进门禁）」一节不是主表，门禁不读。
2. 回归表本身在范围内被修改：`git diff --no-renames --name-only base..head` 含 `docs/regression-matrix.md`。
3. 每个修改点在主表里至少有一行 `来源 Issue` 含它（`OBSOLETE` 行不算），并且**含它的每一个非 `OBSOLETE` 行**都满足：
   - `状态` 为 `OK` 或 `MANUAL`（`GAP` 不通过）；
   - `最后验证` 形如 `<revision 前 8 位> <YYYY-MM-DD>`，且这个 revision 对候选**仍然有效**：等于候选 revision 前 8 位；或者能被 git 解析为唯一的提交、是候选的祖先（`git merge-base --is-ancestor`），且 `git diff --no-renames --name-only <该 revision>..<候选>` 里没有运行产物。运行产物的口径与「豁免清单」相同：不在 `docs/`、`scripts/`、`.github/`、`.claude/` 下、不是根目录 `*.md` 的文件，也不是 fake 上游程序的文件（`internal/testutil/fakeupstream/`、`Dockerfile.fake-upstream`、`docker-compose.go-fake-upstream.yml`；fake 是另一个程序，与产品本身无关，见变更记录 2026-11-30）（脚本里是同一个函数）。验证层不含 `unit` 的行另有一条放宽：此后只改了测试文件（`*_test.go`、`src/` 下的 `*.test.ts`、`*.test.tsx`）时仍有效；`unit` 行、CI 证据与冒烟报告不放宽，改了测试文件就要重跑 CI。解析不了（不存在、前缀不唯一）、不是祖先、此后改了运行产物，都按无效处理并在原因里写明；
   - `证据` 非空（不是空白或 `—`）。`验证层` 为 `unit` 的行可以写 `CI`，也可以把 `CI` 作为一项与其他证据并列（用 `、`、`，`、`,`、`；`、`;`、`+`、`/` 分隔，如 `CI、E28`、`CI / E28`；每个词都是 `CI` 或带数字的 ASCII 词（如 `E28`、`#875`、`9e2c242b`）时，空格也分隔，如 `CI E28`（词两边的 `` ` ``、`**` 先去掉，`` `CI` E28 ``、`` `CI` `E28` `` 同样算）；`CI/CD` 是一个词，不按 `/` 拆开；`CI` 夹在一句话里，如「候选的 CI 结果」「the CI result」，不算，#1151、#1167）：这时脚本还要求该行 revision 有 CI 成功证据，认 fallback 链（`dev_test.md` §2「CI/CD 流程总览」）上任一路径：自建 runner 上 Actions `ci.yml` 的手动运行、dev-test 主机 CI 的提交状态 `host-ci/gates`、GitHub 托管 runner 上 Actions `ci.yml` 的手动运行（`gh api repos/<owner>/<repo>/commits/<完整 SHA>/statuses` 与 `gh api repos/<owner>/<repo>/actions/workflows/ci.yml/runs?head_sha=<完整 SHA>`，运行的 runner 由 job 标签判定，owner/repo 取自 `origin`；同一 revision 各查一次）。运行要 `status=completed` 且 `conclusion=success` 才算，失败、取消或未完成的不算；`host-ci/gates` 以最新一条状态为准，它的 success 若描述以「纯文档轻量通道」开头（主机 CI 的纯文档轻量通道只跑公开快照、diff 检查与相关文档测试，没跑完整门禁，口径同 `scripts/host-ci/run.py`），不算 CI 证据，原因里写作 `docs-fast-path`，同一 revision 上成功的 `ci.yml` 运行仍算；脚本只读该行 revision 自己的结果，不去找与它同树的其他提交，行的 revision 是与候选同树的提交（#957）时，那个提交自己的完整门禁成功才算（#963）；几条路径都成功时回执按自建 runner Actions、dev-test 主机 CI、GitHub 托管 Actions 的顺序写第一条，runner 判不出来的 Actions 运行记为「Actions（runner 未判定）」，同样认。该行 revision 不是候选的祖先时，只要它与候选的 tree 相同（同一棵代码树，如 PR head 与它的合并提交，#957）也算数，但只限「证据」正好是 `CI` 的行：`CI、E28` 这类组合证据不享受同 tree 豁免，revision 仍须是候选本身或祖先（#1159，与 #1151 之前的口径相同）；脚本输出的「CI 证据回执」（JSON 的 `ci_evidence`）写明候选 SHA、CI 所在 SHA、状态、路径与依据（候选本身、同树、祖先且无运行产物变化）；运行产物有变化的祖先、tree 不同的非祖先仍不通过。读不到结果（`gh` 不可用、认证或网络失败）、没有成功记录或结果不是成功，该行不通过。离线或测试时用环境变量 `RELEASE_GATE_STATUS_FILE` 指向一个 JSON 对象代替读取状态的 `gh`：键是完整 SHA 或至少 8 位的前缀，值是 `host-ci/gates` 的状态（如 `{"fc2bf5f5": "success"}`，字符串 `success` 按完整门禁的 success 算），或像 `gh` 返回的那样写成对象 `{"state": "success", "description": "纯文档轻量通道…"}`：描述以「纯文档轻量通道」开头的 success 与在线读取时一样，记为 `docs-fast-path`、不算 CI 证据（#1167）；没列出的 revision 视为没有状态；`RELEASE_GATE_RUNS_FILE` 同理代替读取运行记录，值是运行列表（每项 `status`、`conclusion`、`runner`，`runner` 为 `self-hosted`、`github-hosted` 或 `null`），设了任一文件就不再调用 `gh`：只设了状态文件时不读运行记录，只设了运行文件时也不读 `host-ci/gates` 状态（视为没有状态）。其他层的 `CI` 只是一段普通证据文字，不触发这项核对；
   - `--phase promote` 时，`验证层` 以 `prod-` 开头的行（`prod-readonly`、`prod-paid`；前缀不区分大小写）不要求上面两条：它们属于晋级后回归，在 `prod` 上验证，由 `--phase tag` 那次要求。这类行仍要存在、状态仍要是 `OK` 或 `MANUAL`（`GAP` 照样不通过）。
   - **发布后检查行不核对日期与证据（#1151，2026-12-14 起）**：回归表「prod 发布后回归」一节的行（ID 形如 `P1`、`P2`，即整个 ID 是字母 `P` 加数字）是 `prod` 激活之后才跑的发布后检查，不属于修改点的日期核对：含它们的修改点（如 #2）只要求这些行存在、`状态` 为 `OK` 或 `MANUAL`（`GAP` 照样不通过），不要求「最后验证」对候选有效、「证据」非空，两个阶段相同；没跑的行保持原值，不必为过门禁写日期或备注（如 P3 不用再以 P1 代替后写日期加备注）。这些行的结果由发布的人在 #2 的晋级后回归评论里记录，门禁 Agent 按 ③ 第 3 项核对评论存在且对应候选 revision；脚本在 `--json` 的 `coverage` 项里用 `post_release` 列出被这样处理的行。ID 不是 `P` 加数字的行（如 `P-1`、`R-P1`）不适用。
4. 或者该修改点在下面「豁免清单」里有一条**有效**豁免，或满足「豁免清单」里的自动豁免。
5. **升级演练由迁移目录的 diff 判定（#1151，两个阶段都核对）**：脚本对 `--base..--head` 做 `git diff --no-renames --name-status -- internal/adapters/sqlite/migrations`，结果写进 `--json` 的 `migrations`（文本输出也列出）。目录里**任何变化**（新增、修改、删除、改名，改名按删除加新增）都表示本版必须真跑升级演练（回归表 R-705-10），不能以 prod 激活代替；这时脚本要求主表有 R-705-10 行（非 `OBSOLETE`），且它的「备注」点名每一个变化的迁移编号（如 `0119`、`0120`），沿用上一版的说法（如「本版没有新迁移」）会因没有点名而失败；它的「最后验证」也必须对候选有效（规则同第 3 项），`--phase promote` 时同样要求，不因该行是 `prod-readonly` 而推迟（演练在晋级之前做），这样只改了上一版已点名过的迁移时，沿用的旧备注也过不了。已知局限（接受现状）：脚本只 diff 迁移目录，迁移的注册（版本号、执行选项）写在 `internal/adapters/sqlite/repository.go`，只改注册不改 SQL 文件时脚本不会要求演练；备注里的编号只认补零写法（`0119`），写成「迁移 118 → 120」会被判没有点名，备注须按补零写法点名。diff 为空时脚本不核对演练，由门禁 Agent 按 ③ 第 5 项核对本版是否真跑过（#1423）；备注写的是不是真实演练结果，由门禁 Agent 按 ③ 第 5 项核对（不论有没有迁移变化，脚本都把这一项列进 Agent 的核对清单）。

「含它的每一行都要有当前验证」比「至少一行」更严：改动了某个 Issue 的代码，这个 Issue 登记过的所有行为都可能受影响。祖先 revision 上的验证只在此后没有运行产物变化时才算数，所以放宽的只是「必须正好是候选」：回归表本身就在候选里，写不出候选自己的 SHA，而只改文档、脚本或 CI 的提交不会让已做的验证失效。

**缺陷不是回归行。** 没修的已知缺陷、待产品决定的问题写在回归表「5. 已知缺陷（不进门禁）」（`缺陷`｜`Issue`｜`记录日期`｜`备注`），由各自的 Issue 跟踪，不拦发布；主表不放「没修的缺陷」。缺陷修好时，在同一改动里写回主表成为回归行，此后按上面的规则核对。

**跑 dev-test 的 fake 行**：`python3 scripts/regression/run-fake-rows.py`（`--dry-run` 只列出要跑的行与命令，`--only <ID,...>` 只跑其中几行）依次运行主表里 `dev-test-fake` 层、状态为 `OK`/`MANUAL`、命令是单条 `python3`/`bash`/`node` 命令的行，逐行打印 `PASS`/`FAIL` 与耗时，输出带本地 `HEAD` 与日期，用来贴证据评论；它不改回归表。

## ①b 发布覆盖清单（每次发布都核对）

① 只核对本次改动涉及的行；①b 是对它的补强：正式发布到 `prod`、打 tag、发 GitHub Release 之前，2D、3D 的 fake 回归与真实补漏都要测到位，**不论本次改了哪些 Issue**（#738）。

回归表「2.1 发布覆盖清单（门禁硬检查）」一节（列：`覆盖面`｜`行`｜`说明`）固定三个覆盖面，`行` 列写主表行 ID（`、` 或 `,` 分隔）：

| 覆盖面 | 含义 |
|---|---|
| `2D（fake）` | `dev-test` fake 形态下 2D 生成与对话 / Agent 流程的回归行 |
| `3D（fake）` | `dev-test` fake 形态下 3D（文生、图生、多视图、加工、转换、三视图转 3D 等）的回归行 |
| `真实补漏` | 为补 fake 缺口而做的真实上游或真实对话模型回归行：`dev-test-live-chat` 的真实对话、真实 2D、`prod-paid` 的真实 3D，以及升级演练行 R-705-10（#1151 起存量库副本在 `dev-test` 上用 fake 数据构造，证据口径见 ③ 第 5 项） |

通过标准（脚本判断）：

1. 回归表有这一节；三个覆盖面都在且每个至少一行；不能出现这三个以外的覆盖面。
2. 清单里的每一行都在主表里，并且和 ① 第 3 条对修改点行的要求完全相同：`状态` 为 `OK` 或 `MANUAL`（`GAP`、`OBSOLETE` 不通过），`最后验证` 对候选有效，`证据` 非空（`unit` 行可写 `CI`，同样核对 `host-ci/gates`）。
3. `--phase promote` 时，`prod-` 前缀（不区分大小写）的行按 ① 的推迟规则留到 `--phase tag`；推迟的行仍要存在、状态仍要是 `OK`/`MANUAL`。`--phase tag` 全部要求。

脚本按覆盖面汇总（每个覆盖面几行、通过几行、推迟几行、未通过的行及原因），`--json` 输出里是 `coverage_areas`。清单只放有命令、本次发布能实际跑到的行，不放 `GAP` 行；某个覆盖面暂时没有可用行时，不硬凑，在关联 Issue 里记为缺口（这时门禁判 `FAIL`，直到补上可用的行）。

## ② fake 缺陷全程补齐并有文档记录

通过标准（脚本判断）：

1. 范围内改了 `internal/testutil/fakeupstream/`、`internal/providers/` 或 `internal/catalog/default_catalog.json` 时，必须满足其一：
   - `docs/fake-register.md` 或 `internal/testutil/fakeupstream/register/register.json` 在范围内被修改；
   - 回归表「Fake 与真实的已知差异」一节里有一行 `无新增差异（核对于 <revision 前 8 位> <YYYY-MM-DD>）`，且这个 revision 对候选**仍然有效**（#1227）：等于候选 revision 前 8 位；或者能被 git 解析为唯一的提交、是候选的祖先（`git merge-base --is-ancestor`），且 `git diff --no-renames --name-only <该 revision>..<候选>` 里既没有运行产物（口径与 ① 第 3 条、「豁免清单」相同，脚本里是同一个函数），也没有上面三个范围（`internal/testutil/fakeupstream/`、`internal/providers/`、`internal/catalog/default_catalog.json`）的文件。这一行比 ① 第 3 条多排除这三个范围：fake 上游程序的文件按 ① 的口径不算运行产物，但这一行担保的正是「到该 revision 为止 fake 与真实没有新增差异」，此后再改 fake 上游、Provider 或 Catalog，就得重新核对。回归表本身就在候选里，写不出候选自己的 SHA，所以这一行写实际核对过的那个 revision；与候选同树但不是祖先的提交不算。有多行时任一行有效即可；解析不了（不存在、前缀不唯一）、不是祖先、此后改了运行产物或这三个范围的文件，都按无效处理，原因里逐行写明并点名文件（三个范围的文件与其余运行产物分开列，各最多列 5 个）。脚本在 `--json` 的 `fake.no_new_diff_checks` 里逐行给出是否有效与依据（候选本身、祖先且此后无运行产物与 fake 范围变化），文本输出同样标注。不要求这一行时（范围内没有改这三个范围，或 fake 登记表已在范围内修改），脚本仍逐行标注是否有效，但不因此产生失败原因。
2. 回归表必须有「Fake 与真实的已知差异」一节，其中的表（列：`差异`｜`状态`｜`Issue`｜`记录日期`｜`备注`）：
   - 不得有 `OPEN` 行，不论本次是否改了 fake；
   - `ACCEPTED` 行的 `备注` 必须写明用户明确接受的日期（`YYYY-MM-DD`）；
   - 状态只能是 `OPEN`、`FIXED`、`ACCEPTED`。

门禁 Agent 另外核对（脚本判断不了）：DEV → TEST → 回归过程中发现的每一处真实与 fake 的差异，都已经回灌进 fake 并**合并进候选 revision**（不是停在未合并的分支里），或登记为 `ACCEPTED`；回灌按 `docs/fake-upstream-policy.md`「真实结果回灌 fake」的完成标准，登记表条目与 `docs/fake-register.md` 一致。

## ③ 验收证据齐全

由门禁 Agent 用只读的 `gh issue view`、`gh api` 核对，脚本只列出清单：

1. 候选 revision 在 `dev-test` 的机器冒烟报告 L0、L1、L1 Agent 三层都是 `pass`，`failed=0`、`skipped=0`、`soft_failed=0`、`passed>0`（口径见 `docs/deployment.md` §4「机器冒烟报告」；Agent 不登录主机，以 #2 或关联 Issue 里引用该报告的评论为准）。
2. #2 里有该候选 revision 的 `dev-test` 验收证据评论（L0、L1、L1_agent、related），评论里的 revision 是候选完整 SHA，链接真实指向本仓库对应评论。
3. 晋级前回归证据（`dev-test` 上本次相关回归）存在且对应候选 revision；打 tag 前的第二次运行还要求晋级后回归证据（`prod` 上的回归）存在且对应候选 revision。
4. 回归表里每一行的 `证据` 链接能打开，且记录的是该行「最后验证」revision 上的结果，而该 revision 已由脚本判定对候选有效（①）；抽查不够：本次修改点涉及的行逐条核对。`unit` 行的 `CI` 证据由脚本核对提交状态，不需要链接。发布后检查行（`P1`、`P2` 等，① 第 3 项，#1151）不按本项核对「最后验证」，它们的结果按第 3 项的晋级后回归评论核对。
5. 发布覆盖清单（①b）每个覆盖面的行，证据都对应其「最后验证」revision 且对候选有效；「真实补漏」这一面不能只有 fake 证据：`dev-test-live-chat` 行的证据必须来自 live 形态（真实对话模型）的运行记录，`prod-paid`/`prod-readonly` 行的证据必须来自 `prod` 或 `--live-upstream` 形态的运行记录（R-705-10 除外：#1151 起演练的存量库副本在 `dev-test` 上用 fake 数据构造，证据是该演练的报告，见 `docs/deployment.md`「保留数据升级演练」）。真实对话模型采样已做但未达验收口径的 MANUAL 行，「最后验证」可写采样的 revision 与日期（备注写明未达口径与处置，缺口列入发布确认卡风险，由用户在放行时明确接受）；没有采样记录的 MANUAL 行仍判失败（2026-12-05 起，同 v1.9.9 做法写成明文）。升级演练行 R-705-10 每个版本都须有 `upgrade-drill.py` 的真实演练结果，在 CI 之前写好，不得以 `prod` 激活代替（#1423）；没有新迁移时备注写明这一点。是否有新迁移由脚本按迁移目录的 diff 判定（① 第 5 项）：目录里任何变化（新增、修改、改名、删除）都按有新迁移处理，备注点名变化的迁移编号并写演练结果（迁移版本前后、检查项）；没有演练结果或备注没写明，判失败。Agent 复核时可用 `git diff --name-status <上一个运行版本的 tag>..<候选> -- internal/adapters/sqlite/migrations/` 对照脚本输出。
6. **code-review 已执行并修完**：#2 或本次修改点关联的 Issue/PR 里有 code-review 的记录评论，Agent 逐条核对：①评论写明被审范围（`--base..--head`，或各 PR 合并前的 head），审的是最终 diff，不是中间提交；②评论列出每条发现及处理结果（已修、不成立并说明、或用户明确接受），没有未处理项；③被审范围之后，到候选 revision 为止，没有运行产物的变化（口径同「豁免清单」，用 `git diff --no-renames --name-only <被审 head>..<候选>` 核对），有变化就要对变化部分补审；④命中 `AGENTS.md` 与全局规程「需 advisor 复审」条件的 diff（公共接口、数据模型、多模块）另有 advisor 复审记录。只改 `docs/`、`scripts/`、`.github/`、`.claude/`、根目录 `*.md`、fake 上游程序文件的修改点不要求本项。只有口头「已审」、没有可打开的评论，按缺失处理。**没有 code-review 记录或记录不满足上面任一条，一律 `FAIL`，不放过**：Agent 在结论里要求主会话对候选 diff 执行 `/code-review` 并修完发现、把记录评论贴出来，之后重新调用门禁；Agent 自己不替代执行。本项核对的记录由 reviewer 在 `dev-test` 验收之前的整体 code-review 产出，发布轮再核对此后没有未审改动、有就补审并补记录，然后在最终 SHA 上取得 CI 结果（`dev_test.md` §2「主机 CI」的「reviewer 发布轮」），该轮最终的候选就是本版最终候选（见 ⑥）；上面四条的核对标准不变。本项由 Agent 判断，脚本不核对。
7. **发布前核对清单已做（#1151）**：`docs/deployment.md` §5「发布前核对清单」里，按本版内容适用的各项（触发条件写在清单每项里）在 #2 或发布 Issue 的评论里有结果记录；不适用的项记「无」。没有记录的适用项，Agent 在结论里要求补做后再重新调用门禁。本项由 Agent 判断，脚本不核对。

## ⑤ 密钥一致性（#743，脚本判断）

各环境已启用的出图连接与聊天用同一个密钥：`GEMINI_API_KEY`（Google 出图）与 `OPENAI_API_KEY`（GPT 出图，Catalog `openai-images` 的 `api_key_setting`）设了值时都必须等于 `LLM_API_KEY`，并通过网关的不计费对照探测（固定假密钥须 401/403、被检密钥须 400/422）。没有设密钥（Gemini 还包括没设 `GEMINI_NATIVE_BASE_URL`；探测走原生 `v1beta` 路径、密钥放 `x-goog-api-key` 头，#1122）的连接记为未启用（`not_enabled`），不算失败，但会列在报告与门禁输出里供审阅；这条要求只对已启用的连接生效，不对所有使用者硬性要求配置这两个连接。检查由 `scripts/smoke/check-provider-keys.sh` 在目标主机上执行，结果由 `release-env.py` 写进机器报告（`docs/deployment.md` §4「密钥一致性检查」）。门禁按报告字段判断：

1. `--phase promote` 与 `--phase tag` 都要求 `--smoke-report` 给出的 `dev-test` 冒烟报告：`schema` 为 `plinth.smoke-report`、`environment` 为 `dev-test`、`revision` 等于候选完整 SHA（或是候选的祖先且此后没有运行产物变化，见第 6 条）、`checks.L0`/`L1`/`L1_agent` 三层结构都在，且 `provider_keys.status` 为 `pass`。
2. `--phase tag` 另要求 `--prod-key-report` 给出的 `prod` 报告 `production/reports/provider-keys-<revision>.json`：`schema` 为 `plinth.provider-keys-report`、`environment` 为 `prod`、`revision` 等于候选（或是候选的祖先且此后没有运行产物变化，见第 6 条）、`phase` 为 `activate`（激活成功后那次检查覆盖写入；旧的 `--build-on-host` 一步发布已删除，它写的 `phase: release` 报告不再接受，#733），`provider_keys.status` 为 `pass`。`prepare` 写的 `phase: prepare` 报告只证明确认卡之前的状态，不能用于 tag。
3. 没给文件、文件不存在或不是 JSON、旧报告缺字段（缺 `environment` 或 `provider_keys`，#743 之前的报告，先报这一条）、冒烟报告缺三层结构、tag 阶段 `phase` 不对、`status` 为 `skip`、`fail` 或其他值，一律 `FAIL`，原因写进 `reasons`（前缀「密钥一致性：」），`--json` 输出另有 `provider_keys`（`required`、每个环境的 `status`/`reason`/`source`/`not_enabled`、`problems`），文本输出有「密钥一致性（#743）」一行，未启用的连接写在括号里。
4. 报告里只有状态、原因分类（`keys-differ`、`gateway-rejected`、`missing-variable`、`probe-unreachable`、`probe-inconclusive`；发布入口读不到脚本汇总行时记 `check-failed`）、`mode` 与变量名，没有任何密钥内容、地址或主机名。`plan` 模式（开了对齐的 prod 在确认卡前）若还有待对齐的变量，报告记 `fail`/`keys-differ` 并列出 `would_align`：磁盘上仍不相等，不算通过。门禁回显时 `source` 只留文件名，报告里的字符串先过 `[a-z0-9_-]{1,40}` 白名单（不含点，主机名也过不了），不合格的写成 `<非法值>`。
5. 报告由主会话事先用只读的 `release-env.py report <环境> --revision <激活时的 revision> --kind smoke|provider-keys`（没有回填时就是候选；回填后见 ⑥ 第 6 条与本节第 6 条，及开头示例）取到工作树外的文件，再把路径交给门禁；门禁 Agent 自己不对环境运行命令。
6. 报告的 `revision` 与候选不同时，须是 40 位完整 SHA、能在本仓库解析、是候选的祖先，且从它到候选没有运行产物变化（口径与①的「最后验证」一致，运行产物由同一个函数判定）；否则 `FAIL`，原因写明「不是候选的祖先」「改了运行产物」或无法解析。理由：回归证据在激活之后才提交，候选随之前移，而环境上跑的仍是激活时的 revision，报告按它命名。

这一项不属于回归覆盖面，不放进主表的「每次发布必跑」；回归表 G11 只覆盖脚本与门禁逻辑（`unit`）。

## ⑥ 最终 CI 确认（Agent 询问，放行前提）

门禁只放行「开发已全部完成」的候选：被门禁的候选必须是 reviewer 发布轮（`dev_test.md` §2「CI/CD 流程总览」）选定并跑过 CI 的那一个，即版本发布之前的最终候选；其后只改非运行产物的回填提交按第 6 条处理。门禁 Agent 自己无法向用户提问，所以由它在结论里提出这个问题，主会话转问用户，再把答案写进下一次调用：

1. 问题固定为：「候选 revision 是不是本版本发布之前 reviewer 发布轮的最终候选（CI 已在它上面跑过）？即本版本范围内的任务都已开发完毕，候选之后不会再改运行产物。」
2. 调用里没有用户对此问题的明确回答，Agent 判 `FAIL`（原因写「最终 CI 待确认」）并把问题列在结论最前，不继续放行。回答必须是用户在聊天里的原话与日期，主会话的转述不算。
3. 用户答「是」：Agent 再核对不与之矛盾的可查证据，任一条矛盾就 `FAIL` 并写明：本次修改点关联的 Issue 仍有未完成的验收项、未并入的分支或未合并的 PR；回归表有本次修改点的 `GAP` 行；候选不是 `main` 的当前 HEAD 或 `origin/main` 上已有更新的运行产物提交。核对用只读的 `gh` 与 git，Agent 不自行关闭 Issue。
4. 用户答「否」或还在开发：`FAIL`，要求开发完毕后再调用；已有的 CI 与门禁结论不沿用，候选之后改了运行产物就按新候选重走 reviewer 发布轮。
5. 这里的「候选」指本次调用的 `--head`：没有回填时就是 A，回填后是 B（第 6 条）。同一候选已经有「是」的回答，且此后没有运行产物变化（口径同「豁免清单」），重新调用门禁不必再问；回填后回答绑定的是第 6 条问题里写明的那一对 A 与 B：A 不变、`--head` 仍是 B 或只多了不改运行产物的提交才沿用，A 换了（重做过 reviewer 发布轮）就重新询问。
6. 回填提交与候选的关系：reviewer 发布轮选定并跑过 CI 的候选记为 A；A 之后只改非运行产物的回填提交（如回归表回填证据）默认不重走这一轮、不重跑 CI（是否适用由 reviewer 判断并留痕；回填发生在发布轮结束后、reviewer 不再参与时，以本条 Agent 在结论里写明的依据为留痕）。此时门禁调用的 `--head` 取回填后的 `main` HEAD（记为 B；A 在版本分支上，版本 PR 以合并提交合入后 A 是 B 的祖先，#1423），固定问题里的「CI 已在它上面跑过」指 A，B 默认沿用 A 的 CI 结果，前提是 A..B 没有运行产物变化（口径同「豁免清单」，用 `git diff --no-renames --name-only A..B` 核对；有变化就不能沿用，按该节「每版本一次」由用户决定；A 与 B 的 tree 相同时（`git rev-parse <rev>^{tree}` 相等，不要求祖先关系）同样沿用，Agent 在结论里写明依据是祖先还是同树，#957）；第 3 项「候选是 `main` 的当前 HEAD」按 B 判断。A 取 B 里回归表 G2 行「最后验证」写的 revision（解析为完整 SHA，须是 B 的祖先或与 B 的 tree 相同，由 Agent 用只读 git 核对；G2 的来源 Issue 是 #97，不在 ①b 清单里，只有 #97 是本次修改点时脚本才按 ① 核对 G2 行，不能把脚本结果当作这项核对）；转问用户时在固定问题后同时写明 A 与 B 的完整 SHA，让用户知道「候选」指 B、「CI 已在它上面跑过」指 A。这与 `docs/regression-matrix.md` 第 1 节第 2 条的口径相同（非运行产物的范围以「豁免清单」为准）：被测 revision（这里是 A）是候选（这里是 B）的祖先、此后只改了非运行产物，A 上的验证（含 CI）对 B 仍然有效，回填证据产生的文档提交不必为它重跑 CI。
7. 谁在何时触发 CI（#957）：CI 的触发、次数、路径与证据只以 `dev_test.md` §2「CI/CD 流程总览」为准，本项只写门禁怎么核对：CI 只由 reviewer 在发布轮 code-review 之后触发，每个版本以一次成功为准（失败重跑与 P0 例外见该节，P0 单独跑过的 CI 只在同树或祖先且无运行产物变化时算本候选的证据）；Agent 核对的是 ① 的 CI 证据回执（路径、依据）是否出现、各路径的结果是否成功，以及同一候选没有并行跑两条路径；降级记录（自建 runner 不可用的原因）在发布跟踪 Issue 里，Agent 读到即可，缺记录不单独判 `FAIL`。同一棵树只过一次（`scripts/host-ci/run.py` 开跑前预检，已有 success 或同树 success 就沿用，`--force` 才重跑）。CodeQL 是 GitHub 默认设置下的自动安全扫描，自动运行、不由本流程触发；它的结果对发布有什么影响由 reviewer 判断并留痕（记在发布跟踪 Issue），门禁脚本与本项都不核对 CodeQL 的结果，缺这条记录不单独判 `FAIL`。

本项由 Agent 判断，脚本不核对（第 6 条的依据说明与 ① 的 CI 证据回执除外，后者由脚本输出）；回执 JSON 的格式不变，回执出现即表示本项已通过。

## ⑦ 真实 2D 未覆盖是测试缺口（#738，脚本判断）

阶段 3 进过第二轮真实 2D 时（`docs/deployment.md`「阶段 3」），主会话把这一轮的覆盖情况写成一个 JSON 文件，以 `--real-2d-report` 交给门禁，两个阶段规则相同。文件是带 `real_2d` 字段的 JSON 对象：

```json
{"real_2d": {"coverage": "covered | covered_by_substitute_model | not_covered", "original_model": "<原对话模型>", "chat_model": "<实际使用的对话模型>", "reason": "<原因分类>", "probe_report": "<chat_probe 输出文件名>"}}
```

1. `coverage` 为 `not_covered` 一律 `FAIL`，原因写成固定句式「真实 2D 回归本次未覆盖：<原因>，须补测」（前缀「真实 2D：」）。它不能计为通过，也不能写成 skip：模型恢复后重跑第二轮、改写为 `covered` 或 `covered_by_substitute_model` 再跑门禁。用户明确放行时，脚本结论仍是 `FAIL`，放行原话与日期由主会话记在 #2 与阶段 5 确认卡的风险栏，未覆盖项照写。
2. `covered_by_substitute_model` 须同时写 `original_model` 与 `chat_model`，且两者不同，否则 `FAIL`；`covered` 通过。其他值、缺 `real_2d` 对象、文件不存在或不是 JSON 都 `FAIL`。
3. 阶段 4 的预准备把同一个文件交给 `release-env.py prepare prod --real-2d-report <文件>`：`not_covered` 写成预准备记录的提示（`real-2d-not-covered-<原因词>`；原因没过白名单时写 `real-2d-gap-reason-invalid`，卡上显示 `<非法值>`），阶段 5 确认卡的风险栏随之出现同一句式「真实 2D 回归本次未覆盖：<原因>，须补测」，用户放行时看得到；报告本身不成立（读不了、不是 JSON、缺字段、替代模型与原模型相同）时 `prepare` 直接拒绝，不把缺口藏起来；`covered`、`covered_by_substitute_model` 不加风险提示。
4. 回显只留文件名，`reason` 先过 ⑤ 第 4 条的白名单（`chat_probe` 的 `gateway_unreachable`、`limit_reached` 等分类词能过），不合格写成 `<非法值>`；模型名不回显。`--json` 输出另有 `real_2d`（`given`、`source`、`coverage`、`reason`、`problems`）。
5. 不给 `--real-2d-report` 表示本次没有第二轮（fake 一轮没有遗漏），脚本不核对这一项，文本输出写明「未给 --real-2d-report」。进过第二轮却不给文件，属于证据缺失，由门禁 Agent 对照 Issue 里的第二轮记录判断。

## ⑧ 调研与分析记录（#738，只警告）

本次修改点里的每个 Issue（不含无关联 Issue 的 PR）的正文或任意一条评论里应写有阶段 1 的调研或需求分析结论（`docs/deployment.md`「阶段 1」；不要求首行格式，正文或任意评论里含「调研」或「需求分析」字样即视为有，#877）。都没有只输出警告，不改变结论；小修豁免由门禁 Agent 判断，脚本不区分。正文与评论用只读 `gh api` 读取；环境变量 `RELEASE_GATE_COMMENTS_FILE` 指向一个 JSON 对象（Issue 号 → Issue 正文与各评论正文的数组）时代替 `gh`（测试与离线运行）。读不到（没有 `gh`、`origin` 不是 GitHub、接口失败）也只警告。`--json` 输出有 `issue_records`（每个 Issue 的 `missing`、`error`）与 `warnings`，文本输出在「警告（不拦截）」下列出。

## ⑨ 真实调用台账（#779，脚本判断）

`AGENTS.md`「上游接口与 Fake」规定：fake 不全时以 Issue 为单位声明是否允许走真实，一个 API 只走一次，调用后立即回灌 fake 并把登记表条目更新为 `real`。本项把这些要求变成发布前的硬检查。范围只是走「fake 不全」补缺口路径的真实调用（Issue 里声明允许、为补登记表缺口而发起的）；`dev-test` 上 2D 与对话的不限量例外（`docs/fake-upstream-policy.md`「真实调用须先问」）不入台账，也不受「一个 API 只走一次」限制（真实 2D 生图只经脚本级成对开关发起，发布命令没有只开 2D 生图的真实形态，所以不会因发布命令的 `--live-upstream` 或 `--live-chat` 进入台账；带 `--live-upstream` 的发布含 3D 通道，不在例外内）。本次发布涉及这类调用时，主会话把台账写成一个 JSON 文件，以 `--real-calls-report` 交给门禁，两个阶段规则相同：

```json
{"real_calls": [{"api": "<Provider/端点/Offering 或模型/参数形态的稳定键>", "issue": 779, "declared_allowed": true, "count": 1, "register_entry": "<登记表条目 ID>"}]}
```

`declared_allowed` 来自该 Issue「真实调用」小节的声明（没写视为不允许，即 `false`），`count` 是本发布周期内这个 API 的真实调用次数。脚本读候选 revision 与 base 里的 `internal/testutil/fakeupstream/register/register.json`，任一项不满足即 `FAIL`（原因前缀「真实调用：」）：

1. 文件不存在、不是 JSON、没有 `real_calls` 数组，或某项缺字段、字段非法（`issue`、`count` 为正整数，`declared_allowed` 为布尔，`api`、`register_entry` 为非空字符串）。
2. `declared_allowed` 不为 `true`。
3. `count` 大于 1，或同一 `api` 在台账里出现两次以上。
4. `register_entry` 在候选的登记表里不存在、状态不是 `real`、没有样本；或该条目在 base 里已经是 `real`（这个 API 已走过一次，不再走第二次；fake 漂移需要重采时先把条目改回 `constructed`/`gap` 并在 Issue 写明依据）。
5. 该条目相对 base 没有新增样本文件（本次真实调用没有回灌入库）；新增的样本文件在候选 revision 里没有（未入库），或缺 `captured_at` 真实调用日期（`YYYY-MM-DD`）。

回显只留文件名、Issue 号、项序号与固定词，不回显 `api`、条目 ID、样本路径、地址或原始载荷。`--json` 输出另有 `real_calls`（`given`、`source`、`calls`、`problems`）。不给 `--real-calls-report` 表示本次没有真实调用，脚本不核对，文本输出写明「未提供台账，按「本次无真实调用」处理」；门禁 Agent 对照本次涉及 Issue 的「真实调用」小节与 #2 里的真实调用记录判断是否真的没有：有补缺口的真实调用却不给台账属于证据缺失，判 `FAIL`。Issue 正文「真实调用」小节本身由门禁 Agent 读取核对，脚本只核对台账里的 `declared_allowed`。

## ⑩ Codex 审核状态（#738，脚本判断）

本次发布范围（`--base..--head`）里每个已合并的 PR，最后一次 Codex 审核必须已完成、审的是 PR 当前 head、没有未解决发现；后两项在下面「Codex 审核已确认的 PR」台账里有对应的有效确认行时放行（#1111）。两个阶段规则相同，不需要给文件。

- **PR 的来源**：提交标题 `Merge pull request #N …` 的 `N`，加上 `--base..--head` 第一父提交线（`git rev-list --first-parent`）上每个提交所属的已合并 PR（`gh api repos/<仓库>/commits/<SHA>/pulls`，只取 `merged_at` 非空的）。合并提交标题不一定带 PR 号（现行合并写成 `merge: …`），所以以接口为准。没有合并的 PR（例如直接推送的单父提交）不核对。**两父合并提交**（#921）自身查不到已合并 PR 时（本地改基后手工 `merge:`、PR 关闭后本地合入，GitHub 上没标已合并），再查它的第二父提交；仍查不到则 `FAIL`（原因写「合并提交 <前 8 位> 及其第二父提交都不属于任何已合并的 PR」），不当作直接推送；标题已是 `Merge pull request #N …` 的合并提交以 `N` 为准，不走这条检查。
- **状态标记**：Codex 在 PR 评论里留下一行机器可读的 HTML 注释 `<!-- codex-review-state:v1 {"code_review": {"status", "commit_sha", "has_any_findings", "has_unresolved_findings"}, "security_review": {...}} -->`。只认 Codex 自己账号（`chatgpt-codex-connector`）写的评论，别人评论里伪造的标记不算；有多条时取最后更新的一条；只看 `code_review`，`security_review` 不参与。
- **判定**（任一项不满足即 `FAIL`，原因前缀「Codex 审核：」，逐个 PR 写 `#N：…`）：`status` 是 `completed`；`commit_sha` 等于该 PR 当前 head（`gh api repos/<仓库>/pulls/<N>` 的 `head.sha`；合并后 head 不变，旧 head 的审核不算）；`has_unresolved_findings` 是 `false`（`true`、空、缺字段都不算）。没有任何标记（Codex 没审、没触发、评论读不到）也是 `FAIL`：审核未完成。「看到、审核、确认」三步确认台账（#1111，用户 2026-12-10 同意放宽）取代 2026-12-07 的「没有豁免表，也不加用户同意免审的豁免通道」：门禁看的不是 Codex 自己有没有处理完它的发现，而是我们看到了 Codex 的审核结果、做了审核、并确认了每条结果是误报、错误、已修复还是已转 Issue 跟踪（或确认旧 head 只是流程问题）。所以「没有标记、`status` 不是 `completed`、读不到」仍判 `FAIL`（没有「看到结果」），台账只放行下面的两项，不放行免审。
- **确认台账**：见下面「Codex 审核已确认的 PR」一节。有效行只放行「审核的不是 PR 当前 head」与「有未解决发现」（`has_unresolved_findings` 不是 `false`，含空和缺字段）两项；其余原因（没有标记、`status` 不是 `completed`、没有或不合法的 `commit_sha`、读不到 PR 当前 head、读不到评论）不受台账影响。
- **读不到即失败**：PR 列表、PR 的 head 或评论读不到（没有 `gh`、`origin` 不是 GitHub、接口失败）一律 `FAIL`，不当作通过。环境变量 `RELEASE_GATE_CODEX_FILE` 指向一个 JSON 对象时代替 `gh`（测试与离线运行）：`{"pulls": {"<提交 SHA 或前 8 位以上>": [PR 号]}, "prs": {"<PR 号>": {"head": "<完整 SHA>", "comments": [{"author": "...", "body": "...", "updated_at": "..."}]}}}`；第一父提交线上每个提交都要在 `pulls` 里列出（PR 号写整数，直接推送写 `[]`）；两父合并提交写 `[]` 时它的第二父提交也要列出（#921），两边都是 `[]` 判 `FAIL`；漏列、或任一匹配键的值不是整数数组（如 `917`、`["917"]`、`null`）的提交与 `gh` 读不到一样判 `FAIL`。
- **回显**：只留 PR 号、前 8 位 SHA 与固定词；`status` 过 ⑤ 第 4 条的白名单；台账的证据与日期不回显。`--json` 输出另有 `codex`（`given`、`prs`：每个 PR 的 `status`、`problems` 与 `confirmed`，`problems`、`error`、`confirmed`：台账放行的 PR，每项含 `pr`、`sha`（前 8 位）、`conclusion`、`items`（被放行的是「旧 head」「未解决发现」中的哪几项），`unused`：没有放行任何东西的行）。文本输出写「Codex 审核（#738）：N 个 PR，通过 M，其中台账确认 K 个」，并逐条列出台账确认与未用的行，数字与 JSON 一致。

合并前的人工核对（`docs/deployment.md`「Codex 审核」）保留，本项是发布时的第二道核对，不替代它。

## Codex 审核已确认的 PR

台账规则（脚本解析本表，读取方式与「已知无 Issue 引用的提交」相同，文档读不到或表头不全按没有台账处理，即不放行任何东西）：

- 每行写：PR 号（`#N`）、Codex 标记里 `commit_sha` 的前 8 位（小写十六进制）、结论、证据、用户在聊天里明确同意的日期（`YYYY-MM-DD`）。结论只能是下面五个词之一：`误报`（Codex 的发现不成立）、`错误`（Codex 的判断有误、与代码事实不符）、`已修复`（发现属实且已修复）、`已转 Issue`（发现经核实是真缺陷，已有 Issue 跟踪、未在本发布修复，证据列必须写出 Issue 号 `#N`，且不能只写本 PR 自己的号，没有则该行无效）、`旧 head`（Codex 审完后 PR 又推了新提交，属流程问题，不涉及产品代码）。证据写能核对的 Issue、提交或文件位置，不能为空。
- 一行只对应一个 PR，且只对「该 PR 最后一次 Codex 标记里的 `commit_sha` 前 8 位等于本行 SHA」的状态生效；之后 Codex 又留下新标记，行里的 SHA 对不上，旧确认自动失效，须核对新结果后重新登记。SHA 对不上时原因里写明不符，不放行。Codex 在同一个提交上重审（如再次评论 `@codex review`）留下的新标记 `commit_sha` 不变，脚本区分不出，该行会继续生效；同一 head 重审后须人工核对新结果，有新发现就改写或删除该行。
- 结论 `旧 head` 只放行「审核的不是 PR 当前 head」一项；`误报`、`错误`、`已修复`、`已转 Issue` 可放行「有未解决发现」，也可同时放行旧 head 一项，一行可覆盖该 PR 的这两项。一个 PR 的全部问题都被放行才算通过；只放行了一部分、还有别的问题时，该 PR 仍判 `FAIL`。
- 行不合格（PR 号格式不对、SHA 不是 8 位小写十六进制、结论不在五个词内、没有证据、没有用户同意日期或日期不是真实的日历日、同一个 PR 有多行）判 `FAIL`，原因写「确认台账第 N 行…」，不静默放行，也不当作通过；同一个 PR 有多行时每一行都判不合格，哪一行都不放行。不在本次范围内、或范围内但没有可放行问题的行，脚本记为「未用」，不放行任何东西。
- 新增行属于放宽的落地，每一行须用户在聊天里明确同意并写日期；行与证据由人核实后填入，脚本只核对格式与 SHA。

| PR 号 | 审核 SHA 前 8 位 | 结论 | 证据 | 用户同意日期 |
|---|---|---|---|---|
| #894 | 2dfefe00 | 旧 head | Codex 审的是旧 head 2dfefe00，之后 PR 只多了 1 个空提交（让 CodeQL 重新扫描，当前 head 6e396b2b），没有任何文件改动；标记无未解决发现 | 2026-12-10 |
| #958 | a445ecb1 | 旧 head | Codex 审的是旧 head a445ecb1，之后 PR 只多了 1 个本项目 code-review 修复提交（当前 head 0bac849e），改动限于 AGENTS.md、`scripts/release-gate.py` 与其测试，无产品运行代码；标记无未解决发现 | 2026-12-10 |
| #989 | 9ab3cd14 | 旧 head | Codex 审的是旧 head 9ab3cd14，之后 PR 只多了 1 个提交（当前 head c37a0272），只改 `docs/regression-matrix.md`；标记无未解决发现 | 2026-12-10 |
| #936 | 4e1d2d9b | 已修复 | 唯一发现是回归表缺 #932 对应行；`docs/regression-matrix.md` 现有 R-932 行（由 #1101 补入），已按当前 main 核对 | 2026-12-10 |
| #973 | 4100ef85 | 已转 Issue | 唯一发现（严格方式重抽后整组同意未持久化）经核实在 main 仍成立，窄窗口、不会多扣费，由 #1105 跟踪 | 2026-12-10 |
| #982 | aa5648e9 | 已修复 | 4 条发现已逐条核实：采样脚本 3 处漏检（拒绝后新卡标题、回复超时被忽略、金额带 Markdown 标记）已在 #1114（提交 157b32b2）修复并有离线用例；「默认 fake」一条不成立，同类 5 个脚本口径一致、属 `AGENTS.md` 的 dev-test 对话例外 | 2026-12-10 |
| #986 | af6f18a4 | 已转 Issue | 唯一发现（比例卡触发句缺「用户已给头身比就不开卡」条件）经核实在 main 仍成立，非该 PR 引入，由 #871 跟踪 | 2026-12-10 |
| #993 | 5abfb628 | 已转 Issue | 唯一发现（`memory_pages` 在输出缓冲分配前采样、低估峰值）经核实仍成立，只影响可行性实验的测量、不影响内存上限的强制，由 #1106 跟踪 | 2026-12-10 |
| #995 | 81ad29a6 | 已修复 | 导入失败文案已移出 Go、进 Product Schema 中英文案（#1042，提交 b804fb17，Issue #1029），原因码与文案一一对应有测试 | 2026-12-10 |
| #1021 | 2bf04c0d | 已修复 | 3 条发现已逐条核实：accessor 与 bufferView 范围整数溢出、PLY 头部子串匹配已在 #1108（提交 9e98e5f2，Issue #1103）修复并有回归；贴图重复展开的内存放大已被 #1052 限住 | 2026-12-10 |
| #1059 | b17c47d1 | 已修复 | 唯一发现（新增 Adapter 测试用手写 httptest 桩、未走共享 fake）已在 #1114（提交 157b32b2）改接共享 Meshy v2 fake，并做过回退验证 | 2026-12-10 |
| #1080 | 11c36afd | 已修复 | 唯一发现（原生计价回归复用手写 httptest 夹具）已在 #1114（提交 157b32b2）把两个正向用例改接共享 Tripo fake；零发送用例的计数桩合理，保持不变 | 2026-12-10 |
| #904 | 56ed4230 | 旧 head | Codex 审的是旧 head 56ed4230，之后到当前 head 87dae255 为 4 个本项目 code-review 各轮修复提交和 2 个 merge 提交，含 `internal/catalog/default_catalog.json` 的文案改动；Codex 未审这些提交，但均已过本项目审查并合并，标记无未解决发现，该 PR 的后续缺陷另由 #906 跟踪；用户 2026-12-10 在聊天里确认只要最终不是产品代码问题即允许放行 | 2026-12-10 |
| #959 | f08c6ac3 | 旧 head | Codex 审的是旧 head f08c6ac3，之后到当前 head bbc8253d 为 8 个提交（本项目 code-review 各轮修复、文档与采样回填），含 `internal/agents/mock`、`internal/chat`、`default_catalog.json` 等 7 个产品文件；Codex 未审这些提交，但均已过本项目审查并合并，标记无未解决发现，该 PR 的后续缺陷另由 #962、#964 跟踪；用户 2026-12-10 在聊天里确认只要最终不是产品代码问题即允许放行 | 2026-12-10 |
| #1000 | b40b34b5 | 旧 head | Codex 审的是旧 head b40b34b5，之后到当前 head 5f78cf62 为 6 个提交（含已在各自 PR 过审的 #1001、#943 相关改动与 code-review 修复），共 58 个文件、其中 26 个产品文件（sqlite 迁移、providers 等）；Codex 未审这些提交，但均已过本项目审查并合并，标记无未解决发现，该 PR 的后续缺陷另由 #1006 跟踪；用户 2026-12-10 在聊天里确认只要最终不是产品代码问题即允许放行 | 2026-12-10 |
| #1125 | 09b5e71a | 误报 | Codex 对 #1125 最终 head 09b5e71a 的回执是「Didn't find any major issues」，没有任何具体发现；标记里 `has_any_findings` 与 `has_unresolved_findings` 都是空（null）而不是 false，门禁因此判「未写明是否有未解决发现」。没有成立的发现，台账放行的只是这个缺字段；该 PR 对应 Issue #1124、回归行 R-1124 | 2026-12-10 |
| #1084 | 53c0245b | 已修复 | 2 条发现（三视图未写模型说明、计划报价未按蒙版筛选默认模型）已在 #1113（提交 cd67ba44）修复，用例做过回退验证，合并前 Codex 对 #1113 的 P1 也已在同一 PR 内修复；已知差异（执行不套蒙版的工具、文生与背景去除的推荐层）另由 #1115 跟踪 | 2026-12-10 |
| #1172 | c7af8b45 | 已修复 | Codex 审的是 c7af8b45（两条 P2：首轮多调别的工具也不判违规；去背景没覆盖全部部件图、任务失败也算通过），当前 head 为 b705e23b，之后只多 1 个提交（提交标题「fix(smoke): 采样判定口径——第一回复只能调一次 ask_choice，去背景须覆盖全部部件图且任务成功、产物数不少于部件数」），改动限于 `scripts/regression/parts-compliance-live.py`、其测试与 `docs/regression-matrix.md`，不涉及运行产物；两条发现都已在 b705e23b 修复并随 c4cf0598 合入 main，候选 cb18d7d1 的采样用的就是修复后的脚本；#1206 重复同一件事，按已修复关闭 | 2026-12-14 |
| #1181 | 8abd0507 | 已转 Issue | 唯一发现（导入模型可用性重读间隔应由 Product Schema 声明）经核实仍成立，只是把前端常量改为 Schema 配置，不影响产品行为，由 #1203 跟踪 | 2026-12-14 |
| #1184 | acd6133b | 已转 Issue | Codex 的发现（页面内拖动源在首次 dragover 前被移除、types 未记录时，1 秒窗口内拖入的外部文件会被归为页面拖动，且每次 dragover 续期使误判持续）经核实成立，后果是该外部文件不被工作区接管、由浏览器直接打开并替换工作区（不同于 #1054 里同一次拖动中途 types 被重建的另一个残留，那一个不会让浏览器打开文件）；触发要求拖动源在第一次 dragover 前离开文档且 1 秒内再拖入外部文件，范围窄；用户 2026-12-14 接受该取舍并放行合并，其后又指示发布按推荐项处理、中途不问，故维持放行，由 #1204 跟踪，发布轮用真实浏览器脚本复核 | 2026-12-14 |
| #1197 | 0d33155c | 已转 Issue | 2 条发现（未读标记应仅在页面可见时标记已查看；其他会话的已跟踪任务完成时应刷新汇总红点）经核实都仍成立，属体验边角、不影响数据与授权，由 #1205 跟踪 | 2026-12-14 |
| #1221 | 22444f71 | 已修复 | 唯一发现（hook 安装脚本不认改注释前装下的区块，`--apply` 与 `--uninstall` 报错）经核实属实，已在 #1226（提交 033c20d7，Issue #1225）修复并有回归用例；PR 讨论已回复并标记解决，Codex 标记不随讨论解决而更新 | 2026-12-17 |
| #1249 | eac98e90 | 旧 head | Codex 先审了 PR 的第一个提交 b031cc9c（无发现），之后 PR 多了 2 个 reviewer 修复提交（当前 head 5dbcd1f8），都只改 `docs/regression-matrix.md`；PR 合并后在其上评论 `@codex review`，Codex 审了合并提交 eac98e90，标记同样无发现；已合并的 PR 无法再变更 head，脚本只认 PR 当前 head | 2026-12-18 |
| #1251 | 186ae513 | 旧 head | #1251 是上一行（#1249）的台账文档 PR，开着的约 25 分钟里 Codex 没有触发；合并后在其上评论 `@codex review`，Codex 审了合并提交 186ae513，标记已完成、无发现；已合并的 PR 无法再变更 head 92e02807，脚本只认 PR 当前 head；#1251 只改 `docs/release-gate.md` | 2026-12-18 |
| #1498 | 1bb6ec0e | 已转 Issue | 唯一发现（P2：一句话给两个模型提要求、只对其中一个附条件时，另一个也会先问一次）经 reviewer 复现属实，只多问一次、不误扣费，由 #1499 跟踪、排进 v1.10.6；审核后到当前 head 没有改产品代码 | 2027-01-01 |

## 回执

门禁通过时，门禁 Agent 输出一个回执 JSON 块，由人或主会话贴到 #2 的评论里；门禁 Agent 自己不发评论：

```json
{"release_gate": 1, "revision": "<完整 40 位 SHA>", "status": "pass", "rules_version": <本文件变更记录条数>, "base": "<上一个 tag>", "changed_issues": [704, 705], "checked_at": "<UTC 日期>"}
```

晋级时，`prod_promotion` 验收报告（格式 2）的 `release_gate.evidence` 指向这条评论；`scripts/release-env.py prepare prod` 读取该评论，要求其中恰有一个 `release_gate` 块、`revision` 与候选完整一致、`status` 为 `pass`，否则拒绝晋级且不联系目标主机（格式见 `docs/deployment.md` §4）。

## 豁免清单

**自动豁免（#877）**：改动全部落在非运行产物里的 Issue，自动豁免回归表行，不再需要逐条登记，也不需要用户逐次同意。非运行产物的口径与 ① 的运行产物相同（脚本里是同一个函数 `runtime_files`）：`docs/`（`docs/guide/` 除外，它构建进站内教程页，是运行产物，#1470）、`scripts/`、`.github/`、`.claude/`、根目录 `*.md`、任意目录的 `AGENTS.md` 与 `.gitignore`（精确文件名）、fake 上游程序文件（见上）。脚本按下面几条判定，满足才算：

- 该 Issue 在范围内的全部文件（它名下的提交，以及它关联的 PR 里的全部提交，含带 `Issue:` 行的合并提交自己改的文件）里没有运行产物，并且至少有一个文件；没有任何已知文件的 Issue（例如只被 PR 正文的 `Closes #N` 提到）不自动豁免；
- 回归表主表里没有「来源 Issue」含它的有效行（非 `OBSOLETE`）：登记过行的 Issue 照旧按行核对，行是维护者自己的断言，不因豁免被跳过；回归表缺失或没有主表时不判自动豁免（门禁本就因此不通过）；
- 不适用于没有关联 Issue 的 PR（修改点是 PR 号）；
- Issue 之后又改了运行产物（任何一个提交、PR 提交或合并提交带来的），自动豁免随之失效，该 Issue 回到「要有回归表行」。
- 每个版本只开一个 PR（#1423）的后果：版本 PR 的全部文件都算进它关联的每个 Issue，所以同版只要有运行产物改动，只改文档或脚本的 Issue 也不能自动豁免或手工豁免，须在并入版本分支前登记自己的回归表行（判定不变，2026-12-24 起按此执行）。

脚本在输出里把自动豁免与手工登记的豁免分开：`--json` 的 `exemptions.auto`（`issue`、`files`），`coverage[].auto` 为 `true`（其余条目为 `false`），文本输出有「自动豁免」一行；`exemptions.used`、`unused`、`invalid` 只含下表的手工登记。

**手工登记**（下表）：自动豁免成立之前登记的豁免保留为历史记录，不删；它们仍照旧生效，改了运行产物的 Issue 豁免无效（核对的文件与自动豁免相同：Issue 自己的提交，加上它关联的 PR 里的全部提交，含带 `Issue:` 行的合并提交自己改与丢弃的文件）。表里每一条写 Issue（恰好一个 `#N`）、理由和**用户在聊天里明确同意的日期**；没有同意日期的手工条目无效（该 Issue 若满足自动豁免仍然通过）。表里的 #777、#783、#860、#864、#868 是改规则前的逐条登记，改规则后不再需要新增条目。**不再新增；只改非运行产物的 Issue 走自动豁免。**

| Issue | 类别 | 理由 | 用户同意日期 |
|---|---|---|---|
| #777 | 文档/脚本 | 只改 `AGENTS.md`、`dev_ops.md`、`docs/`（含本文件与回归表）与 `scripts/`（门禁脚本及其测试）：写明开发自测只用 fake、fake 不全时的补缺口规则，并新增 ⑨ 真实调用台账检查；未改运行产物 | 2026-12-03 |
| #783 | CI | 只改 `.github/workflows/ci.yml`：go check 作业超时从 30 分钟调到 45 分钟；未改运行产物 | 2026-12-03 |
| #860 | 文档/脚本 | 只改 `docs/regression-matrix.md`、`docs/release-gate.md` 与 `scripts/tests/test_release_gate.py`：v1.9.10 回归矩阵回填、MANUAL 行采样规则与已知无 Issue 引用提交表；未改运行产物 | 2026-12-05 |
| #864 | 文档 | 只改 `docs/deployment.md`：补自定义 `CATALOG_FILE` 的 `result_expired` 升级说明；未改运行产物 | 2026-12-05 |
| #868 | 文档 | 只改 `docs/release-gate.md`：本表新增 #860、#864 与本 Issue，并在变更记录登记这次放宽；未改运行产物 | 2026-12-05 |

## 已知无 Issue 引用的提交

「修改点」一节规定没有 `Issue:` 行的非合并提交判 `FAIL`。历史上已有提交缺这一行且无法改写历史，经用户在聊天里明确同意后列在这里。规则：

- 只认**完整 40 位小写 SHA**；前缀、缩写、大写或其他写法一律无效，脚本报错并判 `FAIL`，不静默放行。
- 每行须有原因和用户在聊天里明确同意的日期（没有则无效，同样判 `FAIL`）。
- 只对 `--base..--head` 范围内真实存在、且确实没有 `Issue:` 行的非合并提交生效；不在范围内的行不放行任何提交，脚本在输出里记为「未用」。放行的提交不进 `untracked_commits`，改列在 `--json` 输出的 `known_untracked.used`（文本输出的「已知无 Issue 引用的提交」一行），可逐条核对。
- 这张表只放行表里列出的提交，不改变其他任何检查：这些提交改动的文件仍按各自情况计入 `files`、`areas` 与回归行的运行产物过期判断。放行的提交不属于任何修改点，它改的运行产物不会被要求有回归行覆盖，因此脚本把这些运行产物逐条列在 `known_untracked.used[].runtime`（文本输出里写作「未经回归行核对的运行产物」，全部列出不截断），并在「需门禁 Agent 核对」里加一项，由门禁 Agent 核对。新增一行属于放宽，须用户在聊天里明确同意并写入变更记录。

| 完整 SHA | 原因 | 用户同意日期 |
|---|---|---|
| d14cb1747d40e8359e480a79da95f419971371f0 | 提交 `ci: PR 只在标为就绪时触发 Actions，推送新提交不再排队跑完整门禁` 在历史上没有 `Issue: #N` 引用，无法改写历史 | 2026-12-03 |
| 1cdfe566131b9816be5796b884eb0528bb63696a | 提交 `test: 验收脚本跟随 Seedream 5.5（#586 浏览器用例与 L5 直连脚本）（#854） (#855)` 是 squash 合并，历史上没有 `Issue: #N` 引用，无法改写历史 | 2026-12-05 |
| 420f1bd7b819196770030b68b94a0dc0068d907c | 提交 `fix: 版本级 code-review 发现的 Tripo 过期处理与文档订正（#852） (#853)` 是 squash 合并，历史上没有 `Issue: #N` 引用，无法改写历史 | 2026-12-05 |
| f4f4119a5ef69c5f66933fbb6ea0f0925a5dc74e | 提交 `fix(threeview): 低对比度主体轮廓识别，三视图主体贴边按轮廓判定 (#828)` 是 squash 合并，历史上没有 `Issue: #N` 引用，无法改写历史 | 2026-12-05 |
| 0da2631eb41e590aa54776a0cf64bc3e49b8afc8 | 提交 `test(fakeupstream): 回灌即梦 ClosedEndpoint 拒绝样本并为图片 fake 加请求标记 (#833)` 是 squash 合并，历史上没有 `Issue: #N` 引用，无法改写历史 | 2026-12-05 |
| 6ddac9ed3446a7343f6ee4bab55f7143797b914a | 提交 `fix(chat): 开选择卡后回复在卡片处结束，不再重复叙述 (#830)` 是 squash 合并，历史上没有 `Issue: #N` 引用，无法改写历史 | 2026-12-05 |
| 3c5c28d0a34aaf7fa55d60454c0267ff855dc142 | 提交 `chore(deps): bump cross-spawn from 7.0.6 to 7.1.2 (#821)` 是依赖升级的 squash 合并，历史上没有 `Issue: #N` 引用，无法改写历史 | 2026-12-05 |
| ccb53df70d7976e830f8f0e485833bafe20e244e | 提交 `docs: AGENTS.md 明确开发全流程以 fake 为主且 fake 对齐官方文档 (#1036)` 是 squash 合并，只改 `AGENTS.md`，历史上没有 `Issue: #N` 引用，无法改写历史 | 2026-12-10 |
| 73ef5cb1b842e116ecec42277de81651c5dd0a5b | 提交 `chore(deps): bump minimatch` 是依赖升级机器人提交，只改 `pnpm-lock.yaml`，历史上没有 `Issue: #N` 引用，无法改写历史 | 2026-12-10 |
| 0952a7813e970d10ec1b978ee14dbf3c5f4b7b3c | 提交 `feat(catalog): 接入 Google Nano Banana 3 原生 generateContent 文生图与图生图 Offering（插队 v1.9.12）(#1120)` 是 squash 合并，提交消息只有 `Refs #1119`、没有 `Issue: #N` 引用，无法改写历史；依据：用户 2026-12-10 在聊天里的答复「你评估吧，不要产生产品bug级就行」授权按评估处理；评估：提交内容已逐行审查并有 Codex 与发布轮 code-review 记录，对应 Issue 为 #1119（回归行 R-1119） | 2026-12-10 |
| c5c1b7a86986359ea27b17030918193082d6e93f | 提交 `feat(catalog): 移除已下线的 Gemini 3 Pro Image，2D 谷歌出图只保留 Nano Banana 3（Schema 配置调整）(#1125)` 是 squash 合并，提交消息只有 `Refs #1124`、没有 `Issue: #N` 引用，无法改写历史；依据：用户 2026-12-10 在聊天里的答复「你评估吧，不要产生产品bug级就行」授权按评估处理；评估：提交内容已逐行审查并有 Codex 与发布轮 code-review 记录，对应 Issue 为 #1124（回归行 R-1124） | 2026-12-10 |
| fe2cdcbe59f28f04d1c5953f69220855aebd5ed1 | 提交 `docs(agents): 精简根目录 AGENTS.md，长规约迁入 docs 细则文档 (#1176)` 是 squash 合并，提交消息只有 `Refs #1175`、没有 `Issue: #N` 引用，无法改写历史；只改 `AGENTS.md`、`docs/dev-acceptance-rules.md`、`docs/fake-upstream-policy.md`、`docs/specgit-project-integration.md` 与 `scripts/tests/test_docs_claims.py`，不含运行产物；对应 Issue 为 #1175 | 2026-12-14 |
| 0a2430a01faced178dd2c3ba19855b392ddefff3 | 提交 `build(deps): bump the npm_and_yarn group across 1 directory with 2 updates` 是依赖升级机器人提交，只升级开发依赖 `ws` 与 `minimatch`，没有 `Issue: #N` 引用，已推送、不改写历史；并入提交 1a85e5ff 写有 `Issue: #1492` | 2027-01-01 |

## ④ 规则自我迭代协议

1. 每次发布后（tag 与 GitHub Release 完成后），门禁 Agent 复盘本次放过了什么、漏掉了什么：有没有发布后才发现的回归、fake 差异、证据缺口，规则或脚本有没有误判。
2. 复盘结论落成对本文件（需要时连同 `scripts/release-gate.py`）的修改建议，**只通过 PR 提交，门禁 Agent 不自行合并**。
3. 规则**只能收紧或补充**。放宽任何检查（删掉一项、降低标准、扩大豁免范围）必须由用户在聊天里明确同意，并写入下面的变更记录：日期、内容、同意依据。
4. 每条规则变更都在下表追加一行；回执里的 `rules_version` 等于本表的行数。

## 变更记录

| 日期 | 内容 | 原因 | 同意依据 |
|---|---|---|---|
| 2026-11-28 | 创建发布门禁：①回归覆盖 100% 修改点、②fake 差异回灌并登记、③验收证据齐全、④规则只收紧的自我迭代协议；晋级 `formal-test` 要求格式 2 验收报告带 `release_gate` 回执 | v1.9.6 带着已知 fake 差异发布，也没有回归测试表（#707） | 新增规则（收紧），无需放宽同意 |
| 2026-11-28 | ①的主表明确为「3. 主表」下的全部表，脚本逐表读取所有行 | 脚本原来只读到第一张表（门禁 5 行），其余小节的行没有被核对（#707） | 修正（收紧），无需放宽同意 |
| 2026-11-28 | 环境名 `formal-test` 改为 `prod`，验收报告键 `formal_promotion` 改为 `prod_promotion`（格式号不变，不保留旧键） | 统一环境命名（#716） | 改名，检查项与标准不变，无需放宽同意 |
| 2026-11-28 | ①放宽「最后验证必须正好是候选」：候选的祖先且此后没有运行产物变化（口径同豁免清单）也有效；新增 `unit` 行证据写 `CI` 时核对 `host-ci/gates` 为 success；回归表新增「5. 已知缺陷（不进门禁）」，缺陷由 Issue 跟踪、不拦发布；脚本加 `--phase promote|tag`，`promote` 不要求 `prod-` 层行的当前验证；新增 fake 行入口 `scripts/regression/run-fake-rows.py`。其余检查（fake 差异表、豁免清单、`Issue:` trailer、状态合法性、`GAP` 要有备注）不变 | 回归表在候选里，写不出候选自己的 SHA；单元行没有认 CI 的办法；没修的缺陷当成 GAP 行拦发布；PROD 层的行只能在晋级后验证（#718） | 放宽的只有「最后验证必须正好是候选」一条，维护者 2026-11-28 在对话中同意（#718）；其余为补充 |
| 2026-11-28 | 新增①b 发布覆盖清单：回归表「2.1 发布覆盖清单（门禁硬检查）」固定 `2D（fake）`、`3D（fake）`、`真实补漏` 三个覆盖面，每个至少一行；清单里的行不论本次改了哪些 Issue 都按①第 3 条核对（`--phase promote` 推迟 `prod-` 行）；门禁 Agent 另核对「真实补漏」的证据来自真实形态 | 维护者在对话中要求「正式发布前让上线门禁过一遍，2D、3D fake、真实补漏都测到位」（#738） | 只收紧，无需放宽同意 |
| 2026-11-29 | 新增 ⑤ 密钥一致性硬检查：`--phase promote` 要求 `dev-test` 冒烟报告 `provider_keys` 为 pass，`--phase tag` 另要求 `prod` 预准备的 provider-keys 报告为 pass；缺文件、缺字段、skip、fail 都判失败；脚本新增 `--smoke-report`、`--prod-key-report` | `dev-test` 真实 2D 回归里 `GEMINI_API_KEY` 与聊天密钥不同、网关 401，事先没有检查（#743） | 新增规则（收紧），无需放宽同意；维护者 2026-11-29 在对话中决定密钥一致并计入上线门禁 |
| 2026-11-29 | ⑤收紧：探测改为对照探测（假密钥 401/403 且被检密钥 400/422 才通过，新增 `probe-inconclusive`）；冒烟报告须有 `checks.L0/L1/L1_agent` 结构；tag 阶段 prod 报告须是激活后（`phase: activate`，或 `--build-on-host` 的 `release`）的检查；旧报告缺字段单独报出；`source` 只回显文件名、报告字符串过白名单。同时按维护者代理决定：未设密钥的连接记 `not_enabled`、不算失败但列出供审阅 | 独立审阅（#743）指出「401 之外一律通过」会把网关异常记成通过；dev-test 只读对照探测确认网关先认证后校验请求体 | 除 `not_enabled` 外都是收紧；`not_enabled` 是维护者代理决定的取舍（不对所有使用者硬性要求配置出图连接），已列在门禁输出里 |
| 2026-11-30 | 运行产物的口径把 fake 上游程序的文件排除在外：`internal/testutil/fakeupstream/`、`Dockerfile.fake-upstream`、`docker-compose.go-fake-upstream.yml` 不再算运行产物（豁免清单与「最后验证对候选仍然有效」共用同一个函数）；只改这些文件的回灌不使既有回归证据失效 | v1.9.7 门禁发现两处 fake 与真实的差异（Jimeng 上游端点关闭的错误形态、fake 对不同请求返回相同字节）要回灌，回灌会改 fake 文件而让已有的回归行失效 | **放宽运行产物的口径**，维护者 2026-11-30 在对话中明确说「Fake回灌不跑CI，Fake属于另外一个程序，与产品本身无关」；其余检查（fake 差异表、豁免要同意日期、`Issue:` trailer、状态合法性、「最后验证」格式、证据非空）不变 |
| 2026-11-30 | ⑤ 放宽「报告 revision 必须正好是候选」：`dev-test` 冒烟报告与 `prod` 密钥报告的 revision 是候选的祖先且此后没有运行产物变化也有效（口径与①的「最后验证」相同）；其余检查（报告结构、`phase`、`status`、`not_enabled` 处理、白名单回显）不变 | v1.9.7 打 tag 时，PROD 回归证据（R-704e、R-704f、R-705-10）要先合入回归表，候选随之前移，而 PROD 与 `dev-test` 上运行的仍是激活时的 revision（运行产物相同），按旧规则 tag 门禁永远过不了，只能重新发布一次环境 | **放宽**，维护者 2026-11-30 在对话中回答「同意放宽」 |
| 2026-11-30 | 运行产物的口径再排除两类不进镜像的文件：任意目录的 `AGENTS.md` 与 `.gitignore`（精确文件名）；其余口径不变 | #757 只改了 `.gitignore` 与 `internal/AGENTS.md`，被口径算成运行产物变化，使 v1.9.7 的 dev-test/PROD 报告与全部回归行判过期，tag 门禁过不了；这两类文件只管 agent 与 git，不进镜像 | **放宽运行产物的口径**，维护者 2026-11-30 在对话中回答「不算，排除」 |
| 2026-11-30 | ③新增第 6 项：门禁 Agent 核对 code-review 已执行且发现已处理（被审范围覆盖最终 diff、每条发现有处理结果、被审范围之后无运行产物变化、命中 advisor 条件的另有复审记录）；纯文档、脚本、CI、fake 程序文件的修改点不要求 | 此前门禁不核对 code-review，是否执行只靠主会话自觉 | 新增规则（收紧），无需放宽同意；维护者 2026-11-30 在对话中要求加 Agent 核对项 |
| 2026-11-30 | ③第 6 项收紧为：缺 code-review 记录一律 `FAIL`、要求执行后再调用；新增 ⑥ 最终 CI 确认：Agent 询问候选上的 CI 是否为版本发布前的最终 CI，用户答「是」且无矛盾证据才放行，否则 `FAIL`、要求开发完毕后再调用 | 维护者要求没有 code-review 就要求执行、不放过；放行前确认 CI 是最终 CI，避免对未开发完的候选放行 | 新增规则（收紧），无需放宽同意；维护者 2026-11-30 在对话中提出 |
| 2026-11-30 | 新增 ⑦ 真实 2D 覆盖硬检查：`--real-2d-report` 的 `real_2d.coverage` 为 `not_covered` 判失败（两个阶段相同），替代模型须与原模型不同；新增 ⑧ 调研与分析记录警告（缺首行「Issue 调研」「需求分析」的评论只警告，不拦截） | 真实 2D 未覆盖是测试缺口，须补测，不能计为通过或 skip（#738、#731） | 新增规则（收紧），无需放宽同意 |
| 2026-12-01 | 新增 ⑨ 真实调用台账硬检查：`--real-calls-report` 逐项核对真实调用已在 Issue 声明允许、每个 API 只调用一次、登记表条目为 `real` 且相对 base 新增了已入库、带日期的样本，任一项不满足判失败（两个阶段相同）；不给台账按「本次无真实调用」处理并交门禁 Agent 核对 | 维护者要求「一个 API 只走一次、回灌可核对」是硬门禁 | #777、#778、#779 |
| 2026-12-01 | ⑨ 第 4 项收紧：base 里已是 `real` 的登记表条目不得再被台账引用（一个 API 只走一次）；发布覆盖清单的「真实补漏」移出 R-704e、R-704f（真实付费 3D），与「3D 一律 fake」一致；升级演练 R-705-10 等其余行不变 | Codex 评审 #778：新增样本路径比较挡不住对已 `real` API 的重复调用；清单仍要求真实付费 3D 与新规矛盾，使每次发布要么违反新规要么过不了门禁。这是放宽（清单变短），经用户在对话里选定方案 A | #779、#777 |
| 2026-12-03 | 放宽：新增「已知无 Issue 引用的提交」表，按完整 40 位 SHA 放行历史上没有 `Issue:` 行且无法改写的提交（脚本解析该表，放行项在 `known_untracked` 与文本输出里可见；格式不对或缺原因、同意日期的行判失败；规则对表里没有的提交不变）；目前只列 d14cb174；豁免清单新增 #777、#783 | v1.9.8 到 v1.9.9 范围内提交 d14cb174 缺 `Issue: #N` 引用，历史无法改写，按旧规则门禁永远过不了；#777、#783 只改文档、脚本与 CI | **放宽**，用户 2026-12-03 在聊天里明确同意（放行 d14cb174 与上述豁免） |
| 2026-12-05 | 放宽：「已知无 Issue 引用的提交」表新增 6 个 squash 合并提交（1cdfe566、420f1bd7、f4f4119a、0da2631e、6ddac9ed 与依赖升级 3c5c28d0）；表的规则与其余检查不变 | v1.9.9 到 v1.9.10 候选范围内这 6 个提交只在正文写 `Closes #N`、`Refs #N` 或没有引用，没有 `Issue: #N` 行，历史无法改写，按现行规则门禁过不了（#860） | **放宽**，用户 2026-12-05 在聊天里明确同意 |
| 2026-12-05 | 放宽：真实对话模型采样已做但未达验收口径的 MANUAL 回归行，「最后验证」可写采样的 revision 与日期，缺口必须在备注与发布确认卡里列出，由用户放行时接受；没有采样记录的 MANUAL 行仍判失败。同时回归表第 6 节（维护规则）「发布的人」一条加了这条例外 | v1.9.9 已按此带缺口放行（R-709-4、R-699d），但规则文字写的是「失败的行不改日期」，做法与规则不一致；v1.9.10 的 R-709-4、R-699d、R-829-1 采样未达口径（#860） | **放宽**，用户 2026-12-05 在聊天里明确同意 |
| 2026-12-05 | 放宽：豁免清单新增 #860（回归矩阵回填与规则明文化）、#864（`result_expired` 升级说明）与 #868（这次豁免登记本身）；三项都只改 `docs/` 与 `scripts/tests/`，未改运行产物，其余检查不变 | v1.9.10 候选范围内这三个 Issue 只改文档（#860 另改门禁测试），回归表没有也不需要对应行，按现行规则门禁过不了（#868） | **放宽**，用户 2026-12-05 在聊天里明确同意 |
| 2026-12-06 | 放宽：豁免清单新增**自动豁免**：改动全部落在非运行产物（口径同 ①，脚本的 `runtime_files`）里、且回归表没有覆盖它的有效行的 Issue，不再需要逐条登记与用户逐次同意，脚本直接判 `exempt`（输出里与手工登记分开列出）；改了运行产物的 Issue 照旧要回归表行，Issue 之后又改了运行产物，自动豁免随之失效；已有的 #777、#783、#860、#864、#868 行保留为历史记录。脚本同时把带 `Issue:` 行的合并提交自己改的文件（`git log --cc`）归入它名下的 Issue（补 #875 第 6 条的缺口，只收紧） | 纯文档、脚本类 Issue 每次发布都要先登记豁免、再请用户同意，门禁自己制造工作，而这类 Issue 不会改变运行的产品（#877） | **放宽**，用户 2026-12-06 在聊天里要求先修复「门禁自己制造工作」，并同意纯文档类 Issue 的豁免由规则自动成立（#876、#877） |
| 2026-12-06 | 放宽：删除「发布前 GitHub Actions 完整 CI（G4）」这一道要求，发布前只用主机 CI（`host-ci/gates`）；`dev_test.md` §2 的两处规则放宽：①只改非运行产物的后续提交可沿用候选的 CI 结果；②同一 revision 已有完整门禁 `host-ci/gates` success 时，视同本机 `--race` 全量已跑。回归表对应的 G4 行删除（`docs/regression-matrix.md`）；其余回归行的状态与日期不动 | 用户决定开发过程不运行 CI、只在 `main` 发布前运行一次；Actions 完整 CI 与主机 CI 重复，且 Actions 已不再自动触发（#876；2026-12-08 核对，API 读回 `ci.yml` 为 `active`，是没有自动事件而不是停用，#957） | **放宽**，用户 2026-12-06 在聊天里明确同意「CI 路径也修改，我们最终只在 main release 之前 CI，开发过程中都不进行 CI」，并同意上述三处放宽 |
| 2026-12-06 | 放宽：升级演练行 R-705-10 在本版相对上一个运行版本**没有新迁移**时，可以用「prod 激活后健康检查与只读检查通过」代替 `upgrade-drill.py`；「最后验证」写该 prod 激活的 revision 与日期，备注必须写明本版没有新迁移、没有跑演练、是以真实激活代替；本版有新迁移时仍须真跑演练。③ 第 5 条写明门禁 Agent 用迁移目录的 diff 核对没有新迁移；回归表第 1 节规则 2、2.1 清单说明与「发布的人」条同步写明 | v1.9.10 没有新迁移，却没有跑演练，规则没有写明这种情况，与「没跑的行不改」冲突；存量库副本要从 prod 复制真实用户数据，对无迁移的版本收益很小。v1.9.9 有新迁移 0118，当时也以激活代替，不符合本条，本条只覆盖没有新迁移的版本 | **放宽**，用户 2026-12-06 在聊天里同意，选择「写明规则：无新迁移可用激活代替」；其余检查不变 |
| 2026-12-06 | 放宽：⑧ 调研与分析记录的认定改为「Issue 正文或任意评论里含「调研」或「需求分析」字样」，去掉评论首行必须是「Issue 调研」「需求分析」的硬格式；⑧ 仍是只警告、不拦截的软检查，`docs/deployment.md` 阶段 1 与 `scripts/release-gate.py` 同步 | 评估结论的落点不固定（子会话回复转写成评论、写进 Issue 正文或评论），首行格式只制造每版 15 条以上被忽略的警告噪音（#877） | **放宽**，用户 2026-12-06 在聊天里同意 |
| 2026-12-06 | 放宽：`AGENTS.md`「架构文档同步」不再要求在文档里标明“未实现或未验收”；已发布内容不留“未部署验收”“待 dev-test 验收”一类状态标记，验证与验收状态只记回归矩阵与 Issue，未实现的部分在文档里给 Issue 指针；已删除 `docs/architecture.md`、`docs/product.md`、`docs/provider-schema-architecture.md` 等文档里能确定无歧义的此类标记（#879），拿不准的保留并记入 #879 | 约 400 处状态标记在功能随 v1.9.10 发布后已过期，与回归矩阵和 Issue 两处记状态会漂移（#879） | **放宽**，用户 2026-12-06 在聊天里同意 |
| 2026-12-06 | 放宽（规约移除）：`AGENTS.md` 不再写任何 CI 规则（「完成的定义」里的 CI 时机整段、「自动化门禁」里的 CI 与主机 CI 复现说明、其余行文里的 CI 字样），CI 的时机、触发与复现方式只以 `dev_test.md` §2 与 `docs/deployment.md` 为准；`scripts/tests/test_docs_claims.py` 不再要求 AGENTS.md 写“开发过程不运行 CI”，改为断言 AGENTS.md 不出现 `CI`（紧邻中文也算）、`GitHub Actions`、`host-ci`、`workflow_dispatch`、`ci.yml` 字样（收紧），并仍扫描它是否出现已废弃表述 | AGENTS.md 与 `dev_test.md` 重复描述 CI 导致多次漂移（#877 评估，#889） | **放宽**，用户 2026-12-06 在聊天里明确要求「AGENTS.md 里把 CI 都移除」并同意；发布门禁检查本身不变，放宽的只是文档一致性测试对 AGENTS.md 的这一项要求 |
| 2026-12-06 | 移除（不是放宽）：仓库删除 CI 工作流文件、自托管 runner 路由与 `run.py --workflows` 的 act 重放（#886、#892），主机 CI（`host-ci/gates`）保留为唯一的完整门禁运行；`dev_test.md` §2 门禁的执行位置标注由「本地 / CI」改为「默认 / `--race` 加跑」，门禁集合与命令不变；主机 CI 入口的 Node/Go 版本改读 `Dockerfile.go-runtime`；`scripts/release-gate.py` 与全部发布门禁检查（含对 `host-ci/gates` 的核对）不变，⑥ 最终 CI 确认的措辞另行订正 | 工作流自 #876 起只剩手动触发且目前无自动事件（#957 核对：状态是 `active`，不是停用），分支保护没有必需检查，是无人使用的备用路径，却占着约 200 行文档与约 300 行守门测试；`--workflows` 重放在工作流只剩手动触发后必然失败（#886）。被移除的是已停用的备用路径，发布门禁的核验来源（`host-ci/gates`）不变 | 用户 2026-12-06 在聊天里明确要求移除所有 CI 流程并保留主机 CI（同意）；不是放宽，发布门禁的各项检查不变 |
| 2026-12-06 | 措辞调整：③第 6 项与 ⑥ 改用「reviewer 发布轮」的口径——发布候选选定后由 reviewer 做 code-review（high）加修复，修复合入后在该轮最终的候选 SHA 上跑一次主机 CI（`host-ci/gates`），这个候选就是本版最终候选；⑥ 的固定问题与 ③第 6 项的记录来源据此改写，其余核对条件、判定标准与脚本不变（`dev_test.md` §2、`docs/deployment.md` 阶段 2、3 同步） | 用户要求去掉所有与 CI 有关的开发流程、只在最后优化门禁，原话「所有关于CI方面的流程都移除，我们最后优化门禁就行。比如，仅review agent自身完成code-review+fix+CI。」（#893） | 不放宽：只改措辞，不删检查项、不降标准、不扩豁免；用户 2026-12-06 在聊天里确认保留主机 CI 并入 reviewer 发布轮，且 ⑥ 只改措辞、不放宽（同意） |
| 2026-12-06 | 措辞澄清：⑥ 新增第 6 条，写明回填提交 B 与候选 A 的关系——门禁 `--head` 取回填后的 `main` HEAD，主机 CI 沿用 A 的结果，前提是 A..B 无运行产物变化；A 取回归表 G2 行的「最后验证」，转问用户时写明 A 与 B；⑥ 引言与「谁在何时运行」注明回填前移按第 6 条处理；脚本与全部检查不变（#898） | ⑥ 原措辞里「CI 已在它上面跑过」与「候选是 main 当前 HEAD」在回填之后互相有张力，实际放行一直按回归表第 1 节第 2 条的口径处理 | 不放宽：只把既有口径写进 ⑥，不删检查项、不扩豁免；用户 2026-12-06 在聊天里选择「写明」（同意） |
| 2026-12-06 | 恢复（不放宽）：恢复手动触发的 GitHub Actions 工作流 `.github/workflows/ci.yml`（`on:` 只有 `workflow_dispatch`）、自托管 runner 路由、`ci-gate-parity.test.ts` 的工作流守门段与 `run.py --workflows` 的 act 重放（重放事件改为 `workflow_dispatch`），撤销 #892 的误删（#900）；主机 CI（`host-ci/gates`）与手动触发的 Actions CI 并存，reviewer 发布轮里两者都可手动触发，`dev_test.md`、`docs/architecture.md` 等文档同步；发布门禁各项检查与 `scripts/release-gate.py` 不变，门禁核对的证据仍是主机 CI 的 `host-ci/gates`，③第 6 项与 ⑥ 的 reviewer 发布轮措辞不变 | #892 把手动触发的 CI 与重放一并删除，超出了用户意图：要的是不自动跑 CI、由 reviewer 自己完成 code-review、修复和 CI，不是不要 CI | 用户 2026-12-06 在聊天里澄清：「我们是手工触发CI，并非是不要CI」，并选择「两者都保留」（主机 CI 与手动触发的 Actions CI）（同意）；不是放宽，发布门禁的各项检查不变 |
| 2026-12-06 | 补充核对口径（收紧）：①第 2 项、①第 3 项与 ③ 第 6 项里 Agent 手动核对的文件列表命令统一写成 `git diff --no-renames --name-only`（此前缺 `--no-renames`；与脚本一致，运行产物被挪进 `docs/` 时删除不再被藏住）；脚本把带 `Issue:` 行的两父合并提交**丢弃**的改动（某个父提交改了、合并结果却与另一个父提交相同、也不同于 git 自己合并结果的文件，git 自己合并报冲突的文件不按它的结果排除，`--cc` 不列）归入它名下的 Issue，并让手工豁免核对的文件与自动豁免相同（含关联 PR 里的全部提交）；措辞澄清（不改检查）：开头示例命令与 ⑤ 第 5 项的 `--revision` 填环境激活时的 revision，⑥ 第 5 项写明「候选」指本次调用的 `--head`、回填后回答绑定第 6 条问题里的 A 与 B | PR #899、#881 的审查发现：命令与脚本口径不一致（#901）；合并提交整体采用一侧时丢弃的运行产物改动不归任何 Issue、手工豁免不看关联 PR 的文件（#875） | 只收紧与澄清，无需放宽同意；⑥ 第 6 条沿用「scripts/ 与 fake 上游算非运行产物」的口径不变，是否收紧留给维护者（#901） |
| 2026-12-06 | 新增 ⑩ Codex 审核状态硬检查：本次范围内每个已合并 PR 的最后一次 Codex 审核（评论里的 `codex-review-state` 标记）须 `status` 为 `completed`、`commit_sha` 等于 PR 当前 head、`has_unresolved_findings` 为 `false`，缺标记、未完成、有未解决发现、读不到 PR 或评论都判失败（两个阶段相同）；`release-env.py prepare prod` 新增 `--real-2d-report`，真实 2D `not_covered` 写进预准备记录，阶段 5 确认卡风险栏写出固定句式；⑦ 与 ⑧ 的规则不变 | Issue #738 第 2、3 项：Codex 审核此前只在合并时人工核对，发布时没有机器核对；真实 2D 未覆盖须在确认卡上让用户看到 | 新增规则（收紧），无需放宽同意 |
| 2026-12-07 | ⑩ 收紧（#921）：两父合并提交自身查不到已合并 PR 时再查第二父提交，仍查不到判失败，不再当作直接推送（`RELEASE_GATE_CODEX_FILE` 注入路径同样要列出第二父提交）；明确 ⑩ 不加「用户同意免审」的豁免通道；`release-env.py prepare` 未给 `--real-2d-report` 时确认卡写「未给真实 2D 报告，未核对」（不拦截），真实 2D 原因词原样写入预准备记录，不再互换 `_` 与 `-` | #738 审查遗留的三处取舍：本地合入的 PR 会绕过 Codex 核对，确认卡漏传报告时没有风险行，原因词显示不可逆 | 新增规则（收紧），无需放宽同意 |
| 2026-12-07 | ⑤ 收紧（#733）：`--phase tag` 的 `prod` 密钥报告只接受 `phase: activate`，旧 `--build-on-host` 一步发布写的 `phase: release` 不再接受（旧入口同时改为拒绝） | 新入口 prepare/activate/finish 已在 v1.9.9、v1.9.10 两次真实 prod 发布中跑通，旧入口按 #733 的约定在跑通后删除 | 新增规则（收紧），无需放宽同意 |
| 2026-12-08 | 新增同树依据与回执，统一 CI 措辞（#957）：①核对 `unit` 行 `CI` 证据时，除「祖先且此后无运行产物变化」外接受「与候选 tree 相同」，脚本新增 `ci_evidence` 回执（候选 SHA、CI 所在 SHA、状态、依据）；⑥ 第 6 条同样接受同树并要求写明依据，新增第 7 条：CI 规则只指向 `dev_test.md` §2「CI/CD 流程总览」，写明门禁核对什么、同一棵树只过一次、CodeQL 不属门禁；运行产物口径、其余各项检查与判定标准不变，运行产物有变化的祖先与 tree 不同的非祖先仍判不通过；`dev_test.md` 说明 Actions 是已启用而非停用，对 2026-12-06 两行里「Actions 已手动停用」的说法订正 | tree 相同即代码相同，合并提交与 PR head 之间的 CI 结果无需重跑；两条 CI 路径并存、Actions 是否停用的说法互相矛盾，曾在同一周期里出现两个候选各过一次 CI（#957） | 新增依据（同一棵树的证据本就等价，不动运行产物口径），无需放宽同意；范围与口径以维护者在 #957「范围」第 2 条写明的要求为准（Issue 明确「不放宽任何现有口径」）；维护者 2026-12-08 在聊天里要求处理 CICD 相关 Issue，未单独就本条另行表态 |
| 2026-12-08 | 放宽：CI 证据按 fallback 链认可（#957）：①核对 `unit` 行 `CI` 证据时，除 dev-test 主机 CI 的 `host-ci/gates` 外，自建 runner 上与 GitHub 托管 runner 上 Actions `ci.yml` 手动运行（`status=completed`、`conclusion=success`，同候选、同树或祖先且无运行产物变化）同样算 CI 证据，回执 `ci_evidence` 增加「路径」字段；链条与触发规则（只在 code-review 之后由 reviewer 触发、最佳情况下整个版本只触发一次、`ci.yml` 的 `runner` 输入与自建 runner 默认、同一棵树只过一次）统一写在 `dev_test.md` §2「CI/CD 流程总览」，本文件与其他文档只指向它；`AGENTS.md` 只增加一句指向该节的指针；运行产物口径、其余检查项和判定标准不变，失败或取消的运行、运行产物有变化的祖先与 tree 不同的非祖先仍判不通过 | 原先门禁只认 `host-ci/gates`，而 `dev_test.md` 等又说 Actions 可作替代，两处互相矛盾；自建 runner 掉线时没有可用的落地路径（#957） | 维护者 2026-12-08 在聊天里同意并给出：Action Runner > 本地 DEV-TEST > GitHub Runner 都是 fallback 机制；发布门禁依 fallback 机制认可；CI 只在 code-review 之后触发且只能由 reviewer 触发、整个版本发布前最佳情况下只触发一次 |
| 2026-12-08 | 措辞改写，仅措辞，判定口径不变（#960）：⑥ 第 6 条把「回填提交沿用候选的 CI 结果」写成默认沿用、是否适用由 reviewer 判断并留痕，发布轮结束后的回填以本条 Agent 写明的依据（祖先或同树）为留痕；⑥ 第 7 条的 CodeQL 句去掉「不属于发布门禁、不计入 CI 次数」的固定写法，改为自动运行、不由本流程触发、结果对发布的影响由 reviewer 判断并留痕，门禁脚本与本项仍不核对 CodeQL 的结果、缺这条记录不单独判 `FAIL`（与原先不属门禁时的核对范围相同）；「手工登记」一段注明表里的历史豁免不再新增、只改非运行产物的 Issue 走自动豁免；脚本、运行产物口径、豁免判定与其余各项检查不变 | `dev_test.md` §2 写明 CI/CD 没有固定例外、例外由 reviewer 判断并留痕，本文件的相关措辞对齐（#960） | 不放宽也不收紧：只改措辞，沿用与豁免的判定口径与脚本行为都不变；依据是 Issue #960 里维护者 2026-12-08 的决定与归类表，未另行取得其他同意 |
| 2026-12-10 | 放宽：⑩ 新增「Codex 审核已确认的 PR」确认台账（「看到、审核、确认」三步）：台账里有效的行（PR 号、Codex 标记里 `commit_sha` 前 8 位、结论 `误报`/`错误`/`已修复`/`已转 Issue`/`旧 head`、证据、用户同意日期；`已转 Issue` 的证据须写 Issue 号）只放行「审核的不是 PR 当前 head」与「有未解决发现」两项，SHA 对不上、缺证据或日期、结论不合法的行判失败；没有标记、`status` 不是 `completed`、读不到仍判失败；`--json` 的 `codex` 新增 `confirmed` 与 `unused`，文本输出补「其中台账确认 K 个」。**取代** 2026-12-07 的「⑩ 不加用户同意免审的豁免通道」 | v1.9.12 候选有 16 个 PR 判失败：6 个是 Codex 审完后 PR 又推了新提交（旧 head，流程问题，不是产品代码问题），10 个在 Codex 标记里仍有未解决发现但已被我们逐条核对；门禁要看的是我们看到了、审核了、确认了，不是 Codex 自己有没有处理完（#1111） | **放宽**，用户 2026-12-10 在聊天里明确同意，原话口径：看到 Codex 的处理结果、有审核结果、确认了误报、错误或修复，三步做了就算通过；旧 head 属于流程控制问题，不属于产品代码问题 |
| 2026-12-10 | 放宽：「已知无 Issue 引用的提交」表新增 2 个提交（ccb53df7 AGENTS.md 文档提交、73ef5cb1 依赖升级机器人提交）；表的规则与其余检查不变 | v1.9.10 到 v1.9.12 候选范围内这 2 个提交没有 `Issue: #N` 行，历史无法改写，按现行规则门禁过不了（#1117） | **放宽**，用户 2026-12-10 在聊天里明确同意（“同意，列入”） |
| 2026-12-11 | 放宽：「已知无 Issue 引用的提交」表新增 2 个提交（0952a781 的 #1120 与 c5c1b7a8 的 #1125，提交消息只有 `Refs #N`）；「Codex 审核已确认的 PR」台账新增 #1125 一行（结论 `误报`，Codex 无发现、标记的未解决发现字段为空）；表的规则与其余检查不变 | v1.9.10 到 v1.9.12 候选范围内这 2 个提交没有 `Issue: #N` 行，历史无法改写；#1125 的 Codex 标记 `has_unresolved_findings` 为空，按现行规则门禁过不了（#1144） | **放宽**，用户 2026-12-10 在聊天里明确同意：「你评估吧，不要产生产品bug级就行」（授权与评估记录见 #2 评论 7591919670），评估结论是都不涉及产品缺陷 |
| 2026-12-11 | 收紧并补充（#1159，合并 #1151、#963）：（1）① 新增第 5 项，脚本对迁移目录做 `git diff --no-renames --name-status`，目录有任何变化即要求 R-705-10 真跑演练，且该行备注必须点名每个变化的迁移编号、「最后验证」对候选有效（`promote` 阶段也不推迟），两个阶段都核对，`--json` 新增 `migrations`；（2）`unit` 行的「证据」按项识别 `CI`（`CI、E28` 这类并列写法也触发 CI 核对，句子里夹的「CI 结果」不触发）；同 tree 豁免（#957）仍只给证据正好是 `CI` 的行，组合证据的行不因此获得同 tree 豁免，revision 仍须是候选或其祖先；（3）`host-ci/gates` 的 success 若描述以「纯文档轻量通道」开头不再算 CI 证据（原因记 `docs-fast-path`）；（4）③ 新增第 7 项，Agent 核对 `docs/deployment.md` 的「发布前核对清单」在本版适用的项已有结果记录 | v1.9.12 复盘（#1151）：验收记录照搬上一版「没有新迁移」，reviewer 用迁移目录 diff 才发现 0119、0120；`CI、E28` 写法被脚本当作普通文字而不核对 CI，只能改写证据列；#963 记录的轻量通道 success 会被当作完整门禁证据；发布前只读核对没有清单承接 | **收紧**：只增加核对或让核对更严，其中 `CI、E28` 并列写法由不核对变成核对；不降低任何标准，不增加 CI 次数；依据 #1159 的范围说明（维护者经主会话下达），不涉及需要用户明确同意的项 |
| 2026-12-14 | 收紧（#1167）：（1）`unit` 行「证据」的 `CI` 项再认 `/` 分隔（`CI/E28`、`CI / E28`），以及每个词都是 `CI` 或带数字的 ASCII 词时的空格分隔（`CI E28`、`` `CI` E28 ``），`CI/CD` 仍是一个词、不触发，含其他词的句子（「候选的 CI 结果」）仍是一项、不触发；（2）离线状态文件 `RELEASE_GATE_STATUS_FILE` 的值可写成 `{"state", "description"}` 对象，描述以「纯文档轻量通道」开头的 success 与在线读取一致，记为 `docs-fast-path`、不算 CI 证据；写字符串 `success` 仍按完整门禁的 success 算 | #1159 审查记下的两条局限：`CI / E28`、`CI E28` 这类写法不触发 CI 核对；离线复核表达不出纯文档轻量通道，会把它当完整门禁证据 | **收紧**：只让更多写法触发 CI 核对、让离线口径与在线一致；不降低任何标准，不增加 CI 次数，不涉及需要用户明确同意的项 |
| 2026-12-14 | 放宽（#1151）：（1）① 第 3 项新增「发布后检查行」口径：回归表「prod 发布后回归」一节的行（ID 为 `P` 加数字）移出修改点的「最后验证」与「证据」核对，只核对存在与状态为 `OK`/`MANUAL`，两个阶段相同；脚本 `scripts/release-gate.py` 同步（`post_release` 字段、文本输出一行提示）并补单测；这些行的结果由 ③ 第 3 项按 #2 的晋级后回归评论核对，③ 第 4 项同步写明发布后检查行不按该项核对「最后验证」。（2）③ 第 5 项：升级演练行 R-705-10 的证据改认 `dev-test` 上用 fake 数据构造存量库的演练报告，不再要求来自 `prod` 或 `--live-upstream`（发布流程的演练不取 `prod` 数据）。同步 `docs/regression-matrix.md` 第 1、2.1、6 节口径及第 3 节 R-1151、R-705-10、P3 行 | 回归表规则「没跑的行不改日期」与门禁「P1–P6 都要有有效日期」冲突：v1.9.12 因带 `Issue: #2` 的提交使 #2 成为修改点，P3（全量 L1，会调用真实对话模型）只能写日期加备注才过 | **放宽**，用户同意：2026-12-14 在聊天里逐项同意，决策同步记录在 #1151 评论（P1–P6 移出修改点日期核对，当作发布后检查，规则与门禁脚本一致；升级演练不使用 `prod` 数据，存量库在 `dev-test` 上用 fake 数据构造） |
| 2026-12-14 | 放宽：「Codex 审核已确认的 PR」台账新增 #1172、#1181、#1184、#1197 四行（#1172 为已修复（两条发现已在 b705e23b 修复，覆盖审核的不是当前 head 一项），#1181、#1184、#1197 为已转 Issue，分别由 #1203、#1204、#1205 跟踪）；「已知无 Issue 引用的提交」表新增 fe2cdcbe（#1176 的 squash 合并，只改文档）；表的规则与其余检查不变 | v1.9.13 发布门禁预跑只剩这两类，四个 PR 的 Codex 发现：#1172 的两条已在 b705e23b 修复，其余三个 PR 已另开 Issue 跟踪，其中 #1184 的外部文件被浏览器打开的窄场景由用户接受取舍，#1176 是纯文档精简、提交消息缺 `Issue:` 行无法改写历史 | **放宽**，用户同意：2026-12-14 在聊天里答复同意把四个 PR 的 Codex 发现记为已转 Issue 并登记 fe2cdcbe（#1151 评论同步记录）；其中 #1172 原定由 #1206 跟踪，审查核实两条发现已在 b705e23b 修复、#1206 作为重复按已修复关闭，结论据此更正为已修复，放行的仍是同意时的旧 head 与未解决发现两项，不扩大放行范围 |
| 2026-12-17 | 放宽（#1227）：② 第 1 条的 `无新增差异（核对于 <revision> <日期>）` 核对行不再要求 revision 正好是候选前 8 位，改认对候选仍然有效的 revision：等于候选；或能被 git 解析为唯一提交、是候选的祖先，且此后到候选的 `git diff --no-renames --name-only` 里既没有运行产物（口径同 ① 第 3 条），也没有 `internal/testutil/fakeupstream/`、`internal/providers/`、`internal/catalog/default_catalog.json` 的文件（比 ① 多排除这三个范围：fake 上游程序不算运行产物，但正是这一行担保的对象）；与候选同树但不是祖先的提交不算；多行时任一行有效即可，都无效时逐行写明原因并点名文件（三个范围的文件与其余运行产物分开列，各最多列 5 个）；不要求这一行时脚本仍逐行标注是否有效、不产生失败原因；`--json` 的 `fake` 新增 `no_new_diff_checks`（逐行的是否有效与依据），`no_new_diff` 不变，文本输出同步标注；脚本 `scripts/release-gate.py` 同步并补单测；回归表第 4 节的写法说明与回归行 R-1227 在同一改动里同步；其余检查不变 | 回归表读自候选 revision 本身，提交写不出自己的 SHA，原口径在真实 git 流程里无法满足（单测用内存夹具把候选前 8 位直接写进回归表，没有暴露）；v1.9.14 发布门禁预跑时发现：范围内 PR #1217 改了 fake 上游的一处注释、PR #1223 改了 `default_catalog.json` 的对话文案与 revision，登记表无需修改，只能靠这一行过 ② | **放宽**，用户 2026-12-17 在聊天里明确同意（“同意，6 项都按你说的继续”，所指 6 项里的第 2 项即本条放宽；提问原文与逐项内容见 #2 评论 7809267380） |
| 2026-12-17 | 放宽：「Codex 审核已确认的 PR」台账新增 #1221 一行（结论 `已修复`：唯一发现已在 #1226 修复）；表的规则与其余检查不变 | v1.9.14 发布门禁预跑只剩这一条：#1221 的 Codex 标记 `has_unresolved_findings` 为 true，发现已由 #1226（提交 033c20d7）修复、讨论已标记解决，但标记不随讨论解决而更新 | **放宽**，用户 2026-12-17 在聊天里明确同意（“同意，6 项都按你说的继续”，所指 6 项里的第 3 项即本行台账；提问原文与逐项内容见 #2 评论 7809267380） |
| 2026-12-18 | 放宽：「Codex 审核已确认的 PR」台账新增 #1249 一行（结论 `旧 head`：Codex 审的不是 PR 当前 head，之后的 2 个提交只改回归表）；表的规则与其余检查不变 | v1.9.15 晋级门禁预跑只剩这一条：#1249（发布轮回归表回填）合并前 reviewer 在 3 轮门禁里往同一个 PR 推了 2 个修复提交，Codex 没有再审当前 head；合并后在 PR 上评论 `@codex review` 复审，审的是合并提交 eac98e90，脚本仍判失败（Issue #1250） | **放宽**，用户 2026-12-18 在聊天里明确同意（“同意，开 PR”，所指是上一轮提问里的方案 B：台账加 #1249 这一行并开文档 PR；提问原文见 #2 评论） |
| 2026-12-18 | 放宽：「Codex 审核已确认的 PR」台账新增 #1251 一行（结论 `旧 head`：Codex 审的是合并提交，不是 PR 当前 head）；表的规则与其余检查不变 | v1.9.15 晋级门禁预跑只剩这一条：#1251（上一条放宽的台账 PR）在发布范围内，开着时 Codex 没有触发，合并后评论 `@codex review` 复审，审的是合并提交 186ae513，脚本仍只认 PR 当前 head（Issue #1252）；本 PR 自己合并前先让 Codex 审 head，不再需要登记 | **放宽**，用户 2026-12-18 在聊天里明确同意（“同意，继续”，所指是上一轮提问里的：在 #1251 评论 `@codex review`，并在 Codex 审完后开文档 PR 给台账加 #1251 这一行；提问原文见 #2 评论） |
| 2026-12-24 | 放宽（#1386）：任务收尾不再要求 `verify-local.py` 全套，合并前与单个任务发布 `dev-test` 前不再要求本机 `--race` 全量，版本候选仍须有 fallback 链上任一路径的完整门禁成功结果；CI 新增 P0 例外，可在版本发布前单独触发一次，⑥ 第 7 条注明这类结果何时算本候选的证据；脚本、CI 证据口径与其余各项检查不变 | 全套本机门禁与发布前的完整门禁重复，开发过程只做小测试；P0 改动等不到版本发布 | **放宽**，用户 2026-12-24 在聊天里主动提出并要求执行（视为同意）：「约束任务只在 版本发布之前 走一次CI，在开发过程中只做小测试」「P0级改动例外。」；单个任务发布 `dev-test` 前的本机 `--race` 全量，用户同日就此提问答复「免去」 |
| 2026-12-24 | 收紧（#1423）：每个版本只开一个 PR、以一次成功的全量 CI 为准，先在版本分支上完成 `dev-test` 验收再跑 CI，成功后不再改运行产物；⑥ 第 3、6、7 条的措辞随之改为版本分支口径；③ 第 5 项取消「没有新迁移可用 `prod` 激活代替升级演练」，每个版本都在 CI 之前真跑，脚本把它固定列进 Agent 核对清单；脚本判定、CI 证据口径与其余各项检查不变 | v1.9.17 之后一个未发布的版本已合并 53 个 PR、手动运行 7 次 `ci.yml`，多数结果被后续改动作废 | 收紧，用户 2026-12-24 在聊天里主动提出（「每个版本只执行一次PR/MR，每个版本只执行一次全量CI。P0级任务除外。」）并同意按方案修改 |
| 2026-12-30 | 收紧（#1470）：`docs/guide/` 从非运行产物里排除，改教程等于改运行产物，不能沿用旧的 CI 结果，也不再自动豁免 | 使用教程构建进前端 `/help`，镜像内容随它变化 | 收紧，#1470 |
| 2026-12-31 | 放宽：一版的真实对话采样合计不超过 25 次，R-699d、R-709-4 每个场景先跑 1 次；取消原来的 164 次口径。备注须写实际次数，并写明样本少、不能算出错率 | 接入普通 Provider 的版本也要跑 164 次、约 50 分钟，用户认为过度 | **放宽**，用户 2026-12-31 在聊天里主动提出并要求执行（视为同意）：「压到25次以内就行了，100次太夸张了。」 |
| 2027-01-01 | 放宽：①第 3 条，验证层不含 `unit` 的行在「最后验证」之后只改了测试文件时仍有效；`unit` 行、CI 证据（须重跑 CI）、冒烟报告、code-review 范围与豁免口径不变，测试夹具与 `testdata` 不算测试文件 | v1.10.4 第一次 CI 失败后只改了两个测试文件，产品代码不变，却要重跑约两小时的验收，真实对话采样也会超过 25 次上限 | **放宽**，用户 2027-01-01 在聊天里明确同意：对「你同意放宽发布门禁，让“只改测试文件”不再作废已通过的验收结果，并从 v1.10.4 开始生效吗？」答「同意」 |
| 2027-01-01 | 放宽（#1467，只限 v1.10.4）：R-699d、R-709-4 在 47157cf2 上的 14 次真实对话采样，对 e8d0733e 及其后没有产品改动的候选仍有效，不重跑；脚本里是 `KEPT_SAMPLES`，只列这两行与这两个 revision，e8d0733e 之后再改产品代码即失效 | 采样后修了 Tripo 加工超过 150 MB 白扣费，产品代码有变；改的是超限处理与提示，没有改这两行所测的 Agent 规则；重跑会让本版合计 40 次，超过 25 次上限 | **放宽**，用户 2027-01-01 在聊天里明确同意：对「你同意 v1.10.4 沿用修复前的 14 次真实对话采样、不再重跑，并在发布门禁里记为仅限这一版的例外吗？」答「沿用」 |
| 2027-01-01 | 放宽（#1496）：「已知无 Issue 引用的提交」表新增 0a2430a0（依赖升级机器人提交）；「Codex 审核已确认的 PR」台账新增 #1498 一行（已转 Issue #1499）；表的规则与其余检查不变 | v1.10.5 门禁预跑里这两项无法靠补证据通过 | **放宽**，用户 2027-01-01 在聊天里明确同意：对列出的这两处登记答「这两个你处理好就行了」 |
| 2027-01-02 | 放宽（#1501，只限 v1.10.6）：R-699d、R-709-4 在 e6ace009 上的 14 次真实对话采样，对 6567b797 及其后没有产品改动的候选仍有效，不重跑；脚本里的 `KEPT_SAMPLES` 加这两行与这两个 revision，6567b797 之后再改产品代码即失效；用户同意时的候选是 d0bd9eee，之后到 6567b797 仍只改同一处说法判断 | 采样后修了 3D 加工前「要不要先问」的说法判断，没有改这两行所测的画板与画风规则；重跑会让本版合计超过 30 次，超过 25 次上限 | **放宽**，用户 2027-01-02 在聊天里明确同意：对「你同意 v1.10.6 沿用修改前的 14 次画板和画风真实对话采样、不再重跑，并在发布门禁里记为仅限这一版的例外吗？」答「同意」 |
