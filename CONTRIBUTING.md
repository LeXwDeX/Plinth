# 参与开发 / Contributing

中文在前，[English below](#english)。

## 仓库与 CI

- 主仓库在 GitHub：<https://github.com/LeXwDeX/Plinth>。Issue 与 Pull Request 都在这里提交。
- 这是唯一的仓库，不存在第二个可推送的仓库；代码、Issue、PR 与 CI 都在这里。
- 开发过程（草稿 PR、标为就绪、push、合并到 `main`）不触发 CI，贡献者与 Issue、PR 都不需要触发或等待 CI；
  CI 由维护者在发布前对版本分支上的发布候选触发（P0 改动例外），触发人、路径与次数见 `dev_test.md` §2「CI/CD 流程总览」。
  GitHub Actions（`.github/workflows/ci.yml`）只手动触发。公共门禁共三个作业：`frontend`
  （lint、类型检查、单元测试、构建、外链检查）、`go check`（`go vet`、`go build`、公开快照扫描、
  `scripts/tests` 脚本单测、fake 上游整栈冒烟、race 下跳过的 Go 用例）与 `go test race`；其他 CI 路径覆盖同一批测试。CI 不构建镜像（#257），只用公共依赖源，不需要任何密钥。
- 零 Key 的 Mock 自部署冒烟（`scripts/smoke/smoke-public-mock.sh`）不是公共 CI 作业；需要时按
  README「Docker Compose 自部署」在本机运行。改了 README 的部署步骤、`docker-compose.yml` 或
  `.env.example` 时，同步检查该脚本。
- 真实 Provider 付费验收等较重的测试由维护者在内部测试环境执行，不是外部 PR 的
  合并条件。分工细节见 `dev_test.md` §2「CI：GitHub Actions（#257）」里的「CI 与内部验收的分工」。

## 开发环境

| 工具 | 版本 |
|---|---|
| Go | 1.26+（CI 用 1.27） |
| Node.js | 22 |
| pnpm | `package.json` 的 `packageManager`，用 `npm install -g pnpm@12.5.1` 安装（Node 22.21.1 自带的 corepack 0.34.0 经 `corepack enable` 取不到该版本；已启用 corepack shim 时先 `corepack disable`） |
| Python | 3（本地门禁脚本） |
| git | 公开树检查（`public tree`）需要在 Git 仓库内运行 |
| bash、jq | 部分前端测试会调用；缺失时 `pnpm test` 报 `jq: command not found` |
| sqlite3 | `scripts/tests` 的割接验收测试调用 `sqlite3` 命令行；缺失时 31 个用例报 `FileNotFoundError: 'sqlite3'` |
| C 编译器（`gcc` 或 `cc`） | 仅 `--race` 需要（CGO） |
| Docker | 可选，用于构建运行镜像 |

```bash
git clone https://github.com/LeXwDeX/Plinth.git
cd Plinth
pnpm install --frozen-lockfile
pnpm build                                   # 前端输出到 build/go-web
WEB_ASSETS_ROOT=build/go-web go run ./cmd/art-ai
```

不设置任何环境变量时，服务使用 Mock Provider、Mock Agent 和开发身份，监听
`127.0.0.1:13333`，数据写在当前目录的 `data/` 与 `storage-go/`。开发身份只用于本机，
`APP_ENV=production` 时会拒绝启动。

## 测试与门禁

提交 PR 前只需跑受影响的测试与类型检查（如 `go test ./internal/<包>/...`、`pnpm exec tsc --noEmit`、
`pnpm exec vitest run <文件>`），完整门禁在版本发布前统一跑一次。想在本机跑完整门禁时用：

```bash
python3 scripts/verify-local.py           # 十项本地门禁
python3 scripts/verify-local.py --race    # 再加上 race 测试（发布前 CI 必跑，较慢）
```

十项依次是：`pnpm lint`（ESLint 的 `react-hooks/rules-of-hooks`）、`pnpm exec tsc --noEmit`、`pnpm test`、`pnpm build`、`go vet ./...`、
`go test -count=1 ./...`、`CGO_ENABLED=0 go build -trimpath ./cmd/art-ai`、
`bash scripts/check-public-tree.sh`（已跟踪文件不得含内部主机、地址或服务器路径）、
`python3 -m unittest discover -s scripts/tests -p 'test_*.py'`（发布与门禁脚本的单测），以及
fake 上游整栈冒烟的稳定子集 `python3 scripts/smoke/smoke-fake-stack.py`（场景参数见 `dev_test.md` §2）；race 项是
`CGO_ENABLED=1 go test -race -count=1 ./...`。门禁清单的唯一真源是 `dev_test.md` §2「自动化门禁项」，
`src/__tests__/ci-gate-parity.test.ts` 保证本地入口、主机 CI、GitHub Actions 与该清单一致：增删门禁时要
同一提交里一起改。

- 行为改动先写能失败的测试，再改实现；修 bug 时补回归测试。
- 涉及 Provider 上游协议的测试，依据该端点当前的官方文档；测试不得调用真实付费接口，
  用离线 fixture 与 Mock。
- 不要为了让测试通过而放宽断言、跳过测试或改 Mock 期望。

## 代码约定

- **Product Schema 是唯一真源**：Provider、模型、参数、费用、文案和界面配置写在
  `internal/catalog/default_catalog.json`，不要在前端或 HTTP Handler 里另写一份。新增界面文案要同时
  提供中文与英文译文（Catalog 校验会检查已纳入覆盖范围的文案）。
- **统一任务内核**：生成与处理任务的状态只由 `internal/generation` 推进。
- **浏览器最低版本**写在 `package.json` 的 `browserslist`（#387），构建目标、`tsconfig.json` 的 ES `lib` 与 `src/__tests__/browser-support.test.ts` 都跟随它。
  `tsc --noEmit` 会拒绝超出该版本的 ES 内置 API（如 `Object.groupBy`）；较新的 Web API（`AbortSignal.any`、Popover 等）由该测试扫描，
  有特性检测保护的用法在该行或上一行写 `browser-support: allow`。
- 改动模块职责、依赖方向、数据契约或部署结构时，同步更新 `docs/architecture.md` 及其 `docs/architecture/` 分册里对应的细则。
- 不提交密钥、`.env`、数据库或生成的资产；文档和代码里不写具体服务器地址。

## 提交与 PR 规范

- 提交信息用 `类型(范围): 摘要`，类型取 `feat`、`fix`、`docs`、`test`、`refactor`、`ci`、`chore`
  等，例如 `fix(i18n): ...`、`ci: ...`。中文或英文均可，摘要说明改了什么。
- 外部贡献者的一个 PR 只做一件可以独立验证的事（维护者每个版本只开一个版本 PR，见 `dev_test.md` §2「CI/CD 流程总览」）；在描述里写清动机、改动、验证方法和结果
  （跑了哪些测试、输出是什么）以及未验证的部分，并关联对应 Issue。
- 外部贡献者的 PR 经维护者审查后合入当前的版本分支 `release/vX.Y.Z`，随版本 PR 进入 `main`；开发过程中不触发 CI，CI 在发布前统一运行（维护者对发布候选运行一次）；维护者自己的交付按
  `docs/git-delivery.md`「Git 交付授权与协作约定」执行。
- Issue 与 PR 的语言：外部贡献者可以用英文；维护者的记录用中文。

## 许可证

Apache-2.0，见 [LICENSE](LICENSE) 与 [NOTICE](NOTICE)。提交贡献即表示你同意按该许可证发布你的贡献；此前的贡献仍按 MIT 授权。

---

<a id="english"></a>

## Repository and CI

- The main repository is on GitHub: <https://github.com/LeXwDeX/Plinth>. Open issues and pull
  requests there.
- This is the only repository; there is no second repository to push to. Code, issues, pull
  requests and CI all live here.
- CI does not run during development (draft PRs, ready PRs, pushes, merges to `main`); contributors,
  issues and pull requests neither trigger nor wait for it. A maintainer triggers it on the exact
  release candidate of the version branch before a release (P0 fixes are the exception); who triggers it, which path it takes and how often are
  written only in `dev_test.md` §2, "CI/CD 流程总览" (in Chinese). GitHub Actions
  (`.github/workflows/ci.yml`) is manual-only. The public checks are three jobs:
  `frontend` (lint, type check, unit tests, build, external-link check), `go check` (`go vet`,
  `go build`, public-tree scan, `scripts/tests` unit tests, fake-upstream stack smoke, the Go tests
  skipped under `-race`) and `go test race`; every CI path covers the same tests. CI does not build images (#257). They use
  public package sources only and need no secrets.
- The zero-key Mock self-deploy smoke (`scripts/smoke/smoke-public-mock.sh`) is not a public CI
  job; run it locally after following the README "Self-deploy with Docker Compose" steps when
  needed. When you change the README deployment steps, `docker-compose.yml` or `.env.example`,
  check that script too.
- Heavier testing, such as paid acceptance against real Providers, is run by the maintainers
  in internal test environments and is not a merge requirement for external PRs. The split is described in `dev_test.md` §2, "CI：GitHub Actions（#257）", item "CI 与内部验收的分工" (in Chinese).

## Development setup

| Tool | Version |
|---|---|
| Go | 1.26+ (CI uses 1.27) |
| Node.js | 22 |
| pnpm | the `packageManager` in `package.json`; install with `npm install -g pnpm@12.5.1` (the corepack 0.34.0 bundled with Node 22.21.1 cannot fetch it through `corepack enable`; if the corepack shims are already enabled, run `corepack disable` first) |
| Python | 3 (local check script) |
| git | the `public tree` check must run inside a Git repository |
| bash, jq | used by some frontend tests; without them `pnpm test` fails with `jq: command not found` |
| sqlite3 | the cutover acceptance tests in `scripts/tests` call the `sqlite3` command line; without it 31 cases fail with `FileNotFoundError: 'sqlite3'` |
| C compiler (`gcc` or `cc`) | needed only by `--race` (CGO) |
| Docker | optional, to build the runtime image |

```bash
git clone https://github.com/LeXwDeX/Plinth.git
cd Plinth
pnpm install --frozen-lockfile
pnpm build                                   # the frontend goes to build/go-web
WEB_ASSETS_ROOT=build/go-web go run ./cmd/art-ai
```

With no environment variables set, the service uses the Mock Provider, the Mock Agent and
a development identity, listens on `127.0.0.1:13333`, and writes data to `data/` and
`storage-go/` in the current directory. The development identity is for local use only;
the service refuses to start with it when `APP_ENV=production`.

## Tests and checks

Before opening a PR, run only the tests and type checks your change affects (such as
`go test ./internal/<package>/...`, `pnpm exec tsc --noEmit` or `pnpm exec vitest run <file>`); the full
set runs once before a release. To run the full set locally:

```bash
python3 scripts/verify-local.py           # the ten local checks
python3 scripts/verify-local.py --race    # plus the optional race test (always run in the pre-release CI, slower)
```

The ten checks are `pnpm lint` (ESLint's `react-hooks/rules-of-hooks`), `pnpm exec tsc --noEmit`,
`pnpm test`, `pnpm build`, `go vet ./...`, `go test -count=1 ./...`,
`CGO_ENABLED=0 go build -trimpath ./cmd/art-ai`, `bash scripts/check-public-tree.sh`,
`python3 -m unittest discover -s scripts/tests -p 'test_*.py'` and the stable subset of the
fake-upstream stack smoke `python3 scripts/smoke/smoke-fake-stack.py` (scenarios in
`dev_test.md` §2); the race check is
`CGO_ENABLED=1 go test -race -count=1 ./...`. The single source of truth for the list is
`dev_test.md` §2; `src/__tests__/ci-gate-parity.test.ts` keeps the local script, host CI and
GitHub Actions in line with it, so change them together in one commit when you add or remove a
check.

- For behavior changes, write a failing test first, then change the code; add a regression
  test when fixing a bug.
- Tests of a Provider's upstream protocol follow that endpoint's current official
  documentation. Tests must not call real paid APIs; use offline fixtures and the Mock.
- Do not loosen assertions, skip tests or change Mock expectations just to make tests pass.

## Code conventions

- **The Product Schema is the single source of truth**: Providers, models, parameters,
  prices, UI text and UI settings live in `internal/catalog/default_catalog.json`; do not
  duplicate them in the frontend or HTTP handlers. New UI text needs both Chinese and
  English translations (the Catalog check enforces this for the covered sections).
- **One task kernel**: only `internal/generation` advances the state of generation and
  processing tasks.
- **Minimum browser versions** are declared in `package.json`'s `browserslist` (#387); the build
  target, the ES `lib` in `tsconfig.json` and `src/__tests__/browser-support.test.ts` follow it.
  `tsc --noEmit` rejects ES built-ins newer than that floor (for example `Object.groupBy`); newer
  Web APIs (`AbortSignal.any`, Popover, ...) are scanned for by that test. Feature-detected use
  goes with a `browser-support: allow` comment on that line or the one above.
- When you change module responsibilities, dependency direction, data contracts or the
  deployment layout, update `docs/architecture.md` (and the matching detail under
  `docs/architecture/`) in the same change.
- Never commit secrets, `.env`, databases or generated assets, and do not write concrete
  server addresses into docs or code.

## Commits and pull requests

- Commit messages use `type(scope): summary`, with types such as `feat`, `fix`, `docs`,
  `test`, `refactor`, `ci` and `chore`, for example `fix(i18n): ...` or `ci: ...`. Chinese or
  English is fine; the summary says what changed.
- Keep one independently verifiable change per PR. In the description, give the motivation,
  the change, how you verified it and the result (which tests you ran and their
  output), what is not verified, and the related issue.
- A PR from an external contributor is merged after a maintainer has reviewed it; CI does not
  run automatically during development and is run once before a release; the maintainers' own delivery follows the Git delivery authorization in
  `docs/git-delivery.md` ("Git 交付授权与协作约定").
- Language of issues and pull requests: external contributors may write in English; the
  maintainers' records are in Chinese.

## License

Apache-2.0, see [LICENSE](LICENSE) and [NOTICE](NOTICE). By contributing you agree that your contribution
is released under that license; contributions made before the change remain under MIT.
