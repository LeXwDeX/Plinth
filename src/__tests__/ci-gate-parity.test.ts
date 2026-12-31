import { execFileSync } from 'node:child_process';
import { mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { describe, expect, it } from 'vitest';
import { isAlias, parseDocument, visit } from 'yaml';

/**
 * 门禁对齐守门（#257）。dev_test.md §2「自动化门禁项」是门禁的唯一真源：每项写明
 * 门禁名「…」与执行位置（本地 + CI / 仅本地 / 仅 CI / 仅 Actions）。这里要求：
 * - 标为 CI 的每项命令逐字出现在恰好一个 CI 作业里，同一项的命令在同一作业、按 §2 顺序；
 *   CI 作业里没有 §2 以外的命令；CI 只有 GitHub Actions（.github/workflows/ci.yml），不构建镜像（#257）；
 * - 本地入口（scripts/verify-local.py）默认集合 GATES 的门禁名与顺序等于标为本地的各项，
 *   --race 加跑的 RACE_GATE 等于唯一标为仅 CI 的一项；
 * - 标为仅 Actions 的一项补跑 race 作业跳过的用例（#1388）：命令恰好点名源码里所有因 race 跳过的用例；本地入口与主机 CI
 *   的普通 go test 已包含它们，所以不另跑；
 * - 本地入口、主机 CI（scripts/host-ci）与 ci.yml 的命令参数一致（#86）：本地命令只能比 §2 多出
 *   已登记的放宽项（单包超时、关闭增量、丢弃构建产物），环境变量一致；主机 CI 跑完整的
 *   `verify-local.py --race`，其 GOFLAGS 不得带入跳过或削弱测试的开关；
 * - ci.yml 用 yaml 库结构化解析（#86）：引号键、流式 `{}`、锚点别名等写法都归一成同一结构，
 *   门禁步骤上出现 if、continue-on-error、shell、env 等字段，或作业级 if/needs/strategy，都会被拒绝。
 * - 触发（#876、#900、#957）：ci.yml 的 `on:` 只有 workflow_dispatch（唯一输入 `runner`），没有 pull_request、push 等自动触发；开发过程不自动跑 CI，
 *   CI 只在 code-review 之后触发，且只能由 reviewer 触发，发布前最佳情况只触发一次；取得 CI 结果是 fallback 链（自建 runner 上的 Actions >
 *   dev-test 主机 CI > GitHub 托管 runner 上的 Actions），发布门禁认可链上任一路径；工作流版本与 Dockerfile.go-runtime 一致，
 *   主机 CI 入口的 Node/Go 版本取自 Dockerfile.go-runtime。
 * - runner（#685、#957）：三个作业的 runs-on 逐字等于同一条表达式：输入 `runner` 默认 self-hosted（自建 runner），只有显式选 github-hosted 才用托管 runner；
 *   该表达式按输入值求值核对，`ubuntu-latest` 与 `self-hosted` 只允许出现在该表达式与输入定义里。
 * 其余检查（并发分组、权限）仍按文本解析，只依赖这些文件现有的固定写法；写法变了先改这里的解析。
 */
const read = (path: string) => readFileSync(path, 'utf8');

const GATE_COMMAND = /^(?:pnpm |node |go |python3 |[A-Z_]+=|bash scripts\/)/;
const PLACEMENTS = {
  '本地 + CI': { local: true, ci: true, actionsOnly: false },
  仅本地: { local: true, ci: false, actionsOnly: false },
  '仅 CI': { local: false, ci: true, actionsOnly: false },
  '仅 Actions': { local: false, ci: true, actionsOnly: true },
};

interface Gate {
  name: string;
  local: boolean;
  ci: boolean;
  /** Runs in GitHub Actions only: the plain go test gate of the local entry point and the host CI already covers it. */
  actionsOnly: boolean;
  commands: string[];
}

function devTestGates(): Gate[] {
  const text = read('dev_test.md');
  const start = text.indexOf('### 自动化门禁项');
  const end = text.indexOf('\n### ', start + 1);
  expect(start).toBeGreaterThan(-1);
  return text
    .slice(start, end)
    .split('\n')
    .filter((line) => /^\d+\. /.test(line))
    .map((line) => {
      const head = /^\d+\. \*\*[^*]+\*\*「([^」]+)」（([^）]+)）：/.exec(line);
      expect(head, line).not.toBeNull();
      const placement = PLACEMENTS[head![2] as keyof typeof PLACEMENTS];
      expect(placement, `${head![1]}: unknown placement ${head![2]}`).toBeDefined();
      const commands = [...line.matchAll(/`([^`]+)`/g)]
        .map((m) => m[1])
        .filter((span) => GATE_COMMAND.test(span));
      expect(commands.length, head![1]).toBeGreaterThan(0);
      return { name: head![1], ...placement, commands };
    });
}

interface LocalGate {
  name: string;
  argv: string[];
  env: Record<string, string>;
}

function verifyLocal(): { gates: LocalGate[]; race: LocalGate } {
  const output = execFileSync('python3', ['scripts/verify-local.py', '--list-gates'], { encoding: 'utf8' });
  return JSON.parse(output);
}

/** Flags the local gate adds on top of dev_test.md §2 (each is documented there): they only relax a limit or skip an artifact. */
const LOCAL_ONLY_FLAGS: string[][] = [['--incremental', 'false'], ['-timeout=30m'], ['-o', '/dev/null']];

function docCommand(command: string): { env: Record<string, string>; argv: string[] } {
  const tokens = command.split(' ').map((token) => token.replace(/^'(.*)'$/, '$1'));
  const env: Record<string, string> = {};
  while (tokens.length && /^[A-Z_]+=/.test(tokens[0])) {
    const [key, value] = tokens.shift()!.split('=');
    env[key] = value;
  }
  return { env, argv: tokens };
}

function stripLocalOnly(argv: string[]): string[] {
  const rest = [...argv];
  for (const flag of LOCAL_ONLY_FLAGS) {
    const at = rest.findIndex((_, index) => flag.every((part, offset) => rest[index + offset] === part));
    if (at > -1) rest.splice(at, flag.length);
  }
  return rest;
}

/** Differences between a local gate and the (first) command §2 documents for it. */
function localArgvProblems(local: LocalGate, gate: Gate): string[] {
  const doc = docCommand(gate.commands[0]);
  const problems: string[] = [];
  if (JSON.stringify(stripLocalOnly(local.argv)) !== JSON.stringify(doc.argv)) {
    problems.push(`${gate.name}: local argv [${local.argv.join(' ')}] differs from §2 [${doc.argv.join(' ')}] beyond the registered local-only flags`);
  }
  if (JSON.stringify(local.env) !== JSON.stringify(doc.env)) {
    problems.push(`${gate.name}: local env ${JSON.stringify(local.env)} differs from §2 ${JSON.stringify(doc.env)}`);
  }
  return problems;
}

/**
 * Runner (#646, #685, #957). Every gate job uses this one expression: the manual run input `runner` defaults to the
 * self-built runner (label azure-f16, a plain custom label that no longer means Azure) and only an explicit
 * `github-hosted` selects ubuntu-latest, the last fallback after the self-built runner and the dev-test host CI.
 * The self-built runner is shared by several projects and is not ephemeral, so every job starts from a clean
 * checkout and the workflow uses no custom secret. `self-hosted` and `ubuntu-latest` may appear nowhere else
 * (the input definition excepted). This is not an isolation boundary: a same-repository branch can still edit this
 * workflow, so workflow changes are reviewed before merge.
 */
const hostedRunner = 'ubuntu-latest';
const selfHostedLabels = ['self-hosted', 'Linux', 'X64', 'azure-f16'];
const runnerRoute = "${{ inputs.runner == 'github-hosted' && 'ubuntu-latest' || fromJSON('" + JSON.stringify(selfHostedLabels) + "') }}";
const runnerInput = `    inputs:
      runner:
        description: 运行在哪类 runner：self-hosted 为自建 runner（默认，首选）；github-hosted 只在自建 runner 与 dev-test 主机 CI 都不可用时作最后兜底
        type: choice
        options:
          - self-hosted
          - github-hosted
        default: self-hosted
`;
const concurrencyGroup = 'ci-${{ github.workflow }}-${{ github.event.pull_request.number || github.ref }}';

/** The workflow text with the route expression and the input definition cut out: what is left must not mention either runner. */
const outsideRoute = (text: string) => text.split(runnerRoute).join('').replace(runnerInput, '');
/** Any mention of the `secrets` context: `secrets.X`, `secrets['X']`, `toJSON(secrets)` and `secrets: inherit` alike. */
const referencesSecrets = (text: string) => /\bsecrets\b/.test(text);
const SELF_HOSTED_MARKERS = /self-hosted|plinth-azure|plinth-trusted-ci|use_self_hosted/;
const HOSTED_RUNNER_MARKERS = /ubuntu-|windows-|macos-|fromJSON/i;

function hasRunnerRoute(text: string): boolean {
  let workflow: Json;
  try {
    workflow = parseWorkflow(text);
  } catch {
    return false;
  }
  const jobs = isMap(workflow.jobs) ? Object.values(workflow.jobs) : [];
  const expressions = [...text.matchAll(/^ {4}runs-on: (.+)$/gm)].map((match) => match[1].trim());
  return jobs.length === 3 && jobs.every((job) => isMap(job) && job['runs-on'] === runnerRoute)
    && expressions.length === 3 && expressions.every((expression) => expression === runnerRoute)
    && !SELF_HOSTED_MARKERS.test(outsideRoute(text)) && !HOSTED_RUNNER_MARKERS.test(outsideRoute(text))
    && text.includes(runnerInput);
}

interface RouteContext {
  inputs: { runner?: string | null };
}

/**
 * Evaluates a runs-on expression of the route's shape for one manual run. Only `inputs.*` paths, string literals,
 * `==`, `&&`, `||`, parentheses and `fromJSON('[...]')` are accepted; `&&` binds tighter than `||` and both return an
 * operand, as in GitHub expressions. A missing input reads as null. String comparison is exact here (GitHub's is
 * case-insensitive); the cases below do not differ by case.
 */
function evaluateRoute(expression: string, context: RouteContext): unknown {
  const body = /^\$\{\{ (.+) \}\}$/.exec(expression)?.[1];
  if (!body) throw new Error(`not a single expression: ${expression}`);
  const withoutStrings = body.replace(/'[^']*'/g, "''");
  const leftover = withoutStrings
    .replace(/fromJSON\(''\)/g, '')
    .replace(/inputs(?:\.\w+)+/g, '')
    .replace(/''|==|&&|\|\||[()\s]/g, '');
  if (leftover !== '') throw new Error(`unsupported expression: ${expression}`);
  const lookup = (path: string) => path.split('.').slice(1).reduce<unknown>((value, key) => (isMap(value) ? value[key] ?? null : null), context.inputs as Json);
  const js = body
    .replace(/fromJSON\('([^']*)'\)/g, (_, json: string) => JSON.stringify(JSON.parse(json)))
    .replace(/'([^']*)'/g, (_, literal: string) => JSON.stringify(literal))
    .replace(/inputs(?:\.\w+)+/g, (path) => JSON.stringify(lookup(path)))
    .replace(/==/g, '===');
  return new Function(`return (${js});`)();
}

const ROUTE_CASES: { name: string; context: RouteContext; expected: unknown }[] = [
  { name: 'default run (no input given, as act replays it)', context: { inputs: {} }, expected: selfHostedLabels },
  { name: 'run with the default input', context: { inputs: { runner: 'self-hosted' } }, expected: selfHostedLabels },
  { name: 'run with an empty input', context: { inputs: { runner: '' } }, expected: selfHostedLabels },
  { name: 'run with an unknown input', context: { inputs: { runner: 'something-else' } }, expected: selfHostedLabels },
  { name: 'run that asks for the GitHub-hosted last fallback', context: { inputs: { runner: 'github-hosted' } }, expected: hostedRunner },
];

/** Inputs the expression routes to the wrong runner, or that it cannot be evaluated for. */
function routeProblems(expression: string): string[] {
  return ROUTE_CASES.flatMap(({ name, context, expected }) => {
    let runner: unknown;
    try {
      runner = evaluateRoute(expression, context);
    } catch (error) {
      return [`${name}: ${(error as Error).message}`];
    }
    return JSON.stringify(runner) === JSON.stringify(expected) ? [] : [`${name}: routed to ${JSON.stringify(runner)}, expected ${JSON.stringify(expected)}`];
  });
}

function hasConcurrencyGroup(text: string): boolean {
  return [...text.matchAll(/^ {2}group: (.+)$/gm)].map((match) => match[1]).join('\n') === concurrencyGroup;
}

function hasSafePermissions(text: string): boolean {
  const blocks = [...text.matchAll(/^permissions:\n((?:[ \t].*\n|\n|#.*\n)*)/gm)];
  const jobs = /^jobs:\n((?:[ \t].*\n|\n|#.*\n)*)/m.exec(text);
  return blocks.length === 1 && blocks[0][1].trim() === 'contents: read' && jobs !== null
    && jobs[1].split('\n').every((line) => {
      if (!line.trim() || /^\s*#/.test(line)) return true;
      if (/^ {2}\S/.test(line)) return /^ {2}[a-z0-9-]+:$/.test(line);
      if (/^ {4}\S/.test(line)) return /^ {4}(?:name|runs-on|timeout-minutes|steps|env):(?:\s|$)/.test(line);
      return /^ {6,}\S/.test(line);
    });
}

function triggerBlock(onBlock: string, trigger: string): string {
  const lines = onBlock.split('\n');
  const start = lines.indexOf(`  ${trigger}:`);
  expect(start, `${trigger} trigger`).toBeGreaterThan(-1);
  const body: string[] = [];
  for (const line of lines.slice(start + 1)) {
    if (/^ {2}\S/.test(line)) break;
    body.push(line);
  }
  return body.join('\n');
}

function validEvents(onBlock: string): boolean {
  return /^ {2}workflow_dispatch:\s*$/m.test(onBlock);
}

// Keys a workflow, job or step may carry. Anything else (if, needs, strategy, continue-on-error, shell,
// env on a step, working-directory, defaults, container, services, ...) can skip or weaken a gate.
const WORKFLOW_KEYS = ['name', 'on', 'permissions', 'concurrency', 'env', 'jobs'];
const JOB_KEYS = ['name', 'runs-on', 'timeout-minutes', 'steps', 'env'];
const USES_STEP_KEYS = ['uses', 'with', 'name'];
const RUN_STEP_KEYS = ['run', 'name'];
const USES_WITH_KEYS = ['node-version', 'cache', 'cache-dependency-path', 'go-version', 'persist-credentials'];
const WORKFLOW_ENV_KEYS = ['NODE_VERSION', 'GO_VERSION'];
const SETUP_COMMAND = 'pnpm install --frozen-lockfile';
/** The only GOFLAGS a job may set: a longer per-package test timeout (at least Go's default 10m). */
const allowedGoflags = (value: unknown) => typeof value === 'string' && /^-timeout=(\d+)m$/.test(value) && Number(/\d+/.exec(value)![0]) >= 10;

type Json = Record<string, unknown>;
const isMap = (value: unknown): value is Json => typeof value === 'object' && value !== null && !Array.isArray(value);
const stray = (value: Json, allowed: string[]) => Object.keys(value).filter((key) => !allowed.includes(key));

/** Parses with a real YAML parser; every spelling (quoted keys, flow style, ...) lands in the same structure. */
function parseWorkflow(text: string): Json {
  const doc = parseDocument(text, { uniqueKeys: true, prettyErrors: false });
  const failures = [...doc.errors, ...doc.warnings].map((error) => error.message);
  visit(doc, {
    Alias: () => void failures.push('YAML alias'),
    Node: (_, node) => {
      if ('anchor' in node && node.anchor) failures.push(`YAML anchor ${node.anchor}`);
      if (isAlias(node)) failures.push('YAML alias');
    },
  });
  if (failures.length) throw new Error(`workflow is not plain YAML: ${failures.join('; ')}`);
  const value = doc.toJS();
  if (!isMap(value)) throw new Error('workflow is not a mapping');
  return value;
}

/** A Go source file: repository path and content. */
type GoFile = [path: string, text: string];

/** Go files that mention the race switch or carry a race build constraint, untracked ones included. */
function raceAwareGoFiles(): GoFile[] {
  const listed = execFileSync('git', ['grep', '--untracked', '-lE', 'raceDetectorEnabled|^//go:build .*race', '--', '*.go'], { encoding: 'utf8' });
  return listed.trim().split('\n').map((path) => [path, read(path)]);
}

/**
 * The commands that run, without -race, exactly the tests that skip themselves under it: one per package, each naming
 * its tests. Only one form of skip is understood, `raceDetectorEnabled` inside a top-level Test function; any other
 * use (a helper, TestMain, a test behind a race build constraint) is a problem, because no command could name it. A
 * file behind a race build constraint may only declare that switch: under another name its uses would go unseen.
 */
function raceSkippedCommands(files: GoFile[]): { commands: string[]; problems: string[] } {
  const problems: string[] = [];
  const packages = new Map<string, Set<string>>();
  for (const [path, text] of files) {
    if (/^\/\/go:build .*\brace\b/m.test(text)) {
      const rest = text.replace(/\/\/.*$/gm, '').replace(/^package \w+$/m, '').replace(/^const raceDetectorEnabled = (?:true|false)$/m, '');
      if (rest.trim()) problems.push(`${path}: a race build constraint may only guard const raceDetectorEnabled; skip with it instead`);
      continue;
    }
    let owner = '';
    for (const line of text.split('\n')) {
      if (/^\S/.test(line) && !/^[})]/.test(line)) owner = /^func (Test(?!Main\()\w*)\(/.exec(line)?.[1] ?? '';
      if (!/\braceDetectorEnabled\b/.test(line.replace(/\/\/.*$/, ''))) continue;
      if (!owner) problems.push(`${path}: raceDetectorEnabled used outside a top-level Test function`);
      else {
        const directory = `./${path.slice(0, path.lastIndexOf('/'))}`;
        packages.set(directory, (packages.get(directory) ?? new Set()).add(owner));
      }
    }
  }
  const commands = [...packages].sort(([a], [b]) => (a < b ? -1 : 1)).map(([directory, names]) => {
    const tests = [...names].sort();
    return `go test -count=1 -run '^${tests.length === 1 ? tests[0] : `(${tests.join('|')})`}$' ${directory}`;
  });
  return { commands, problems };
}

/** Everything that makes the CI workflow differ from "run exactly the §2 CI gates, unconditionally". */
function workflowProblems(text: string, gates: Gate[]): string[] {
  let workflow: Json;
  try {
    workflow = parseWorkflow(text);
  } catch (error) {
    return [(error as Error).message];
  }
  const problems: string[] = [];
  stray(workflow, WORKFLOW_KEYS).forEach((key) => problems.push(`workflow key ${key} is not allowed`));
  if (isMap(workflow.env)) {
    stray(workflow.env, WORKFLOW_ENV_KEYS).forEach((key) => problems.push(`workflow env ${key} is not allowed`));
  } else problems.push('workflow env is missing');
  if (!isMap(workflow.jobs)) return [...problems, 'workflow has no jobs'];

  const ciGates = gates.filter((gate) => gate.ci);
  const owner = new Map<string, string>();
  for (const [jobId, job] of Object.entries(workflow.jobs)) {
    if (!isMap(job)) {
      problems.push(`${jobId}: not a mapping`);
      continue;
    }
    const label = typeof job.name === 'string' ? job.name : jobId;
    stray(job, JOB_KEYS).forEach((key) => problems.push(`${label}: job key ${key} can skip or weaken a gate`));
    if (job.env !== undefined) {
      if (!isMap(job.env)) problems.push(`${label}: env is not a mapping`);
      else {
        stray(job.env, ['GOFLAGS']).forEach((key) => problems.push(`${label}: env ${key} is not allowed`));
        if ('GOFLAGS' in job.env && !allowedGoflags(job.env.GOFLAGS)) {
          problems.push(`${label}: GOFLAGS ${JSON.stringify(job.env.GOFLAGS)} may only raise the per-package test timeout`);
        }
      }
    }
    if (!Array.isArray(job.steps) || job.steps.length === 0) {
      problems.push(`${label}: no steps`);
      continue;
    }
    const commands: string[] = [];
    for (const step of job.steps) {
      if (!isMap(step)) {
        problems.push(`${label}: step is not a mapping`);
      } else if (typeof step.uses === 'string') {
        stray(step, USES_STEP_KEYS).forEach((key) => problems.push(`${label}: step key ${key} on ${step.uses} can skip or weaken a gate`));
        if (!/^[\w.-]+\/[\w.-]+@[0-9a-f]{40}$/.test(step.uses)) problems.push(`${label}: ${step.uses} is not pinned to a commit`);
        if (isMap(step.with)) stray(step.with, USES_WITH_KEYS).forEach((key) => problems.push(`${label}: ${step.uses} input ${key} is not allowed`));
      } else if (typeof step.run === 'string') {
        stray(step, RUN_STEP_KEYS).forEach((key) => problems.push(`${label}: step key ${key} on "${step.run}" can skip or weaken a gate`));
        commands.push(step.run);
      } else {
        problems.push(`${label}: a step with neither uses nor run (${Object.keys(step).join(', ')})`);
      }
    }
    const setup = commands.filter((command) => command === SETUP_COMMAND);
    if (setup.length > 1) problems.push(`${label}: dependency install runs more than once`);
    const steps = commands.filter((command) => command !== SETUP_COMMAND);
    if (steps.length === 0) problems.push(`${label} runs no gate`);
    let cursor = 0;
    let lastGate = -1;
    while (cursor < steps.length) {
      const index = ciGates.findIndex((gate) => gate.commands.every((command, offset) => steps[cursor + offset] === command));
      if (index < 0) {
        problems.push(`${label}: "${steps[cursor]}" is not a CI gate command in dev_test.md §2`);
        cursor++;
        continue;
      }
      if (index <= lastGate) problems.push(`${label}: gates out of dev_test.md §2 order`);
      const gate = ciGates[index];
      if (owner.has(gate.name)) problems.push(`${gate.name} runs more than once in CI`);
      owner.set(gate.name, label);
      lastGate = index;
      cursor += gate.commands.length;
    }
  }
  const missing = ciGates.filter((gate) => !owner.has(gate.name)).map((gate) => gate.name);
  if (missing.length) problems.push(`CI does not run: ${missing.join(', ')}`);
  return problems;
}

describe('CI and local gate parity with dev_test.md §2', () => {
  const gates = devTestGates();

  it('dev_test.md §2 names every gate once, with commands and a placement', () => {
    expect(gates.length).toBeGreaterThan(0);
    gates.forEach((gate) => expect(gate.commands.length, gate.name).toBeGreaterThan(0));
    expect(new Set(gates.map((gate) => gate.name)).size).toBe(gates.length);
  });

  it('the default local run is exactly the gates marked local; --race adds the CI-only gate', () => {
    const local = verifyLocal();
    expect(local.gates.map((gate) => gate.name)).toEqual(gates.filter((gate) => gate.local).map((gate) => gate.name));
    expect([local.race.name]).toEqual(gates.filter((gate) => !gate.local && !gate.actionsOnly).map((gate) => gate.name));
  });

  it('every local gate runs the §2 command, with only the registered local-only flags added', () => {
    const local = verifyLocal();
    const byName = new Map(gates.map((gate) => [gate.name, gate]));
    const problems = [...local.gates, local.race].flatMap((gate) => localArgvProblems(gate, byName.get(gate.name)!));
    expect(problems).toEqual([]);
    // The check must be able to fail: weaken or drop an argument and it is reported.
    const typecheck = local.gates.find((gate) => gate.name === 'frontend typecheck')!;
    expect(localArgvProblems({ ...typecheck, argv: [...typecheck.argv, '--skipLibCheck'] }, byName.get(typecheck.name)!)).toHaveLength(1);
    const race = local.race;
    expect(localArgvProblems({ ...race, env: {} }, byName.get(race.name)!)).toHaveLength(1);
    expect(localArgvProblems({ ...race, argv: race.argv.filter((arg) => arg !== '-race') }, byName.get(race.name)!)).toHaveLength(1);
  });

  it('the Actions-only gate names every test that skips itself under -race, and only those (#1388)', () => {
    // `go test -run` exits 0 when nothing matches, so a renamed or added test must be caught here.
    const files = raceAwareGoFiles();
    const { commands, problems } = raceSkippedCommands(files);
    expect(problems).toEqual([]);
    expect(gates.filter((gate) => gate.actionsOnly).map((gate) => gate.commands)).toEqual([commands]);
    // The check must be able to fail: a new skipped test changes the expected commands, an unnameable skip is reported.
    const skip = 'if raceDetectorEnabled {\n\t\tt.Skip("slow")\n\t}\n}\n';
    const withFile = (path: string, text: string) => raceSkippedCommands([...files, [path, text]]);
    expect(withFile('internal/assets/local/new_test.go', `func TestAnother(t *testing.T) {\n\t${skip}`).commands)
      .toEqual(["go test -count=1 -run '^(TestAnother|TestHighPoly3MFModelXMLScalesWithArchive)$' ./internal/assets/local"]);
    expect(withFile('internal/other/new_test.go', `func TestOther(t *testing.T) {\n\t${skip}`).commands).toHaveLength(2);
    expect(withFile('internal/other/new_test.go', `func skipSlow(t *testing.T) {\n\t${skip}`).problems).toHaveLength(1);
    expect(withFile('internal/other/new_test.go', '//go:build !race\n\npackage other\n\nfunc TestPlainOnly(t *testing.T) {}\n').problems).toHaveLength(1);
    expect(withFile('internal/other/race_test.go', '//go:build race\n\npackage other\n\nconst raceEnabled = true\n').problems).toHaveLength(1);
    expect(withFile('internal/other/main_test.go', `func TestMain(m *testing.M) {\n\t${skip}`).problems).toHaveLength(1);
  });

  it('the GitHub workflow runs every CI gate in exactly one job and nothing else', () => {
    expect(workflowProblems(read('.github/workflows/ci.yml'), gates)).toEqual([]);
  });

  it('groups concurrent runs by pull request number or ref', () => {
    const text = read('.github/workflows/ci.yml');
    expect(hasConcurrencyGroup(text)).toBe(true);
    expect(text).toContain("  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n");
    expect(hasConcurrencyGroup(text.replace('github.event.pull_request.number || ', ''))).toBe(false);
    // Model only the exact expression above, not the GitHub expression engine.
    const cases = [
      { event: 'push', ref: 'refs/heads/main', number: undefined, expected: 'ci-ci-refs/heads/main' },
      { event: 'pull_request', ref: 'refs/pull/100/merge', number: 100, expected: 'ci-ci-100' },
      { event: 'workflow_dispatch', ref: 'refs/heads/main', number: undefined, expected: 'ci-ci-refs/heads/main' },
    ];
    for (const { event, ref, number, expected } of cases) {
      expect(`ci-ci-${number || ref}`, event).toBe(expected);
    }
  });

  it('the workflow has no known internal host literal and pins every action to a commit', () => {
    const text = read('.github/workflows/ci.yml');
    expect(text).not.toMatch(/yc[g]ame|192\.168\.|pkgs\./);
    const uses = [...text.matchAll(/uses: (\S+)/g)].map((m) => m[1]);
    expect(uses.length).toBeGreaterThan(0);
    uses.forEach((ref) => expect(ref).toMatch(/^[\w.-]+\/[\w.-]+@[0-9a-f]{40}$/));
  });

  it('runs every gate job with the one runner expression, self-built by default (#957)', () => {
    const text = read('.github/workflows/ci.yml');
    expect(hasRunnerRoute(text)).toBe(true);
    expect(text.split(runnerRoute)).toHaveLength(4);
    expect(outsideRoute(text)).not.toMatch(SELF_HOSTED_MARKERS);
    expect(outsideRoute(text)).not.toMatch(HOSTED_RUNNER_MARKERS);
    // Any other runs-on fails: a bare label, a hosted default, a fixed list, one job off the expression.
    const withRoute = (replacement: string) => text.replaceAll(runnerRoute, replacement);
    expect(hasRunnerRoute(withRoute('ubuntu-latest'))).toBe(false);
    expect(hasRunnerRoute(withRoute('self-hosted'))).toBe(false);
    expect(hasRunnerRoute(withRoute('[self-hosted, Linux, X64, azure-f16]'))).toBe(false);
    expect(hasRunnerRoute(withRoute(runnerRoute.replace('github-hosted', 'self-hosted')))).toBe(false);
    expect(hasRunnerRoute(text.replace(runnerRoute, 'ubuntu-latest'))).toBe(false);
    // ubuntu-latest and self-hosted are allowed only in the expression and the input definition.
    expect(hasRunnerRoute(text.replace('\nname: CI\n', '\n# 手动运行落回 ubuntu-latest\nname: CI\n'))).toBe(false);
    expect(hasRunnerRoute(text.replace('\nname: CI\n', '\n# runs-on: [self-hosted]\nname: CI\n'))).toBe(false);
    expect(hasRunnerRoute(text.replace('      - run: pnpm test\n', '      - run: pnpm test # self-hosted\n'))).toBe(false);
    // The input keeps its self-built default and its two options.
    expect(hasRunnerRoute(text.replace('        default: self-hosted\n', '        default: github-hosted\n'))).toBe(false);
    const input = (parseWorkflow(text).on as Record<string, Json>).workflow_dispatch as Record<string, Json>;
    expect(Object.keys(input)).toEqual(['inputs']);
    expect(input.inputs).toEqual({
      runner: { description: expect.any(String), type: 'choice', options: ['self-hosted', 'github-hosted'], default: 'self-hosted' },
    });
  });

  it('evaluates the runner expression by input: self-built unless github-hosted is chosen, the hosted runner only as the last fallback', () => {
    expect(routeProblems(runnerRoute)).toEqual([]);
    // The model must be able to fail: each weakened variant misroutes at least one input.
    const variants: [string, string, RegExp][] = [
      ['hosted by default', runnerRoute.replace("== 'github-hosted'", "!= 'self-hosted'"), /unsupported expression|something-else|empty input|no input/],
      ['branches swapped', runnerRoute.replace("&& 'ubuntu-latest' ||", "&& fromJSON('[\"self-hosted\",\"Linux\",\"X64\",\"azure-f16\"]') ||").replace("|| fromJSON('[\"self-hosted\",\"Linux\",\"X64\",\"azure-f16\"]') }}", "|| 'ubuntu-latest' }}"), /GitHub-hosted last fallback|default run/],
      ['hosted only', runnerRoute.replace(`fromJSON('${JSON.stringify(selfHostedLabels)}')`, `'${hostedRunner}'`), /default run/],
      ['self-built only', runnerRoute.replace("'ubuntu-latest'", `fromJSON('${JSON.stringify(selfHostedLabels)}')`), /GitHub-hosted last fallback/],
      ['another label set', runnerRoute.replace('azure-f16', 'plinth-trusted-ci'), /default run/],
    ];
    for (const [label, variant, problem] of variants) {
      expect(variant, label).not.toBe(runnerRoute);
      expect(routeProblems(variant).join('\n'), label).toMatch(problem);
    }
    expect(routeProblems('${{ github.event_name; alert(1) }}').join()).toMatch(/unsupported expression/);
  });

  it('keeps workflow_dispatch with the one runner input and no other', () => {
    const text = read('.github/workflows/ci.yml');
    const onBlock = text.slice(text.indexOf('\non:'), text.indexOf('\npermissions:'));
    expect(validEvents(onBlock)).toBe(true);
    expect(validEvents(onBlock.replace('  workflow_dispatch:', '  missing_workflow_dispatch:'))).toBe(false);
    expect(onBlock).toContain(runnerInput);
    expect(triggerBlock(onBlock, 'workflow_dispatch').replace(runnerInput, '').replace(/^\s*#.*$/gm, '').trim()).toBe('');
  });

  it('is triggered by workflow_dispatch only, with no automatic trigger (#876)', () => {
    // 开发过程（草稿 PR、就绪 PR、合并到 main）不跑 CI；CI 只在 code-review 之后由 reviewer 手动触发。
    const on = parseWorkflow(read('.github/workflows/ci.yml')).on as Record<string, Json | null>;
    expect(Object.keys(on)).toEqual(['workflow_dispatch']);
    // The check must be able to fail: any automatic trigger added next to it is reported.
    const withTrigger = (trigger: string) => read('.github/workflows/ci.yml').replace('\non:\n', `\non:\n  ${trigger}:\n`);
    for (const trigger of ['pull_request', 'push', 'pull_request_target', 'schedule', 'workflow_run']) {
      const mutated = parseWorkflow(withTrigger(trigger)).on as Record<string, Json | null>;
      expect(Object.keys(mutated), trigger).not.toEqual(['workflow_dispatch']);
    }
  });

  it('keeps the CI security preconditions', () => {
    const text = read('.github/workflows/ci.yml');
    expect(hasSafePermissions(text)).toBe(true);
    expect(text.match(/^ {10}persist-credentials: false$/gm)).toHaveLength(3);
    expect(outsideRoute(text)).not.toMatch(/inputs\.use_self_hosted|self-hosted/);
    expect(text).not.toContain('github.event.inputs');
    expect(text.match(/\binputs\.\w+/g)).toEqual(['inputs.runner', 'inputs.runner', 'inputs.runner']);
    expect(referencesSecrets(text)).toBe(false);
  });

  it('rejects every form of the secrets context', () => {
    const text = read('.github/workflows/ci.yml');
    for (const reference of ['${{ secrets.TOKEN }}', "${{ secrets['TOKEN'] }}", '${{ toJSON(secrets) }}', 'secrets: inherit']) {
      expect(referencesSecrets(text.replace('  frontend:\n', `  frontend:\n    # ${reference}\n`)), reference).toBe(true);
    }
  });

  it('rejects extra top-level permissions', () => {
    const text = read('.github/workflows/ci.yml');
    expect(hasSafePermissions(text.replace('  contents: read\n', '  contents: read\n  actions: write\n'))).toBe(false);
    expect(hasSafePermissions(text.replace('  contents: read\n', '  issues: read\n  contents: read\n'))).toBe(false);
  });

  it('rejects job-level permission overrides', () => {
    const text = read('.github/workflows/ci.yml');
    expect(hasSafePermissions(text.replace('  frontend:\n', '  frontend:\n    permissions: write-all\n'))).toBe(false);
    expect(hasSafePermissions(text.replace('  go-check:\n', '  go-check:\n    permissions:\n      issues: write\n'))).toBe(false);
    expect(hasSafePermissions(text.replace('  go-test-race:\n', '  go-test-race:\n    "permissions": {}\n'))).toBe(false);
  });

  it('pins pnpm to the packageManager version in the Dockerfile', () => {
    const packageManager = /"packageManager": "pnpm@([0-9.]+)"/.exec(read('package.json'))![1];
    const dockerfile = /^ARG PNPM_VERSION=([0-9.]+)$/m.exec(read('Dockerfile.go-runtime'))![1];
    expect(dockerfile).toEqual(packageManager);
  });
});

describe('CI workflow gate integrity (#86)', () => {
  const gates = devTestGates();
  const text = read('.github/workflows/ci.yml');
  const mutate = (from: string, to: string) => {
    expect(text, `mutation anchor missing: ${from}`).toContain(from);
    return text.replace(from, to);
  };
  const flagged = (mutated: string, fragment: RegExp | string) => {
    const problems = workflowProblems(mutated, gates);
    expect(problems.length).toBeGreaterThan(0);
    expect(problems.join('\n')).toMatch(fragment);
  };
  const TEST_STEP = '      - run: pnpm test\n';

  it('accepts the checked-in workflow', () => {
    expect(workflowProblems(text, gates)).toEqual([]);
  });

  it('rejects an extra step however its YAML is spelled', () => {
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - run: echo extra\n`), /not a CI gate command/);
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - "run": echo extra\n`), /not a CI gate command/);
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - 'run': 'echo extra'\n`), /not a CI gate command/);
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - {run: echo extra}\n`), /not a CI gate command/);
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - { "run": "echo extra" }\n`), /not a CI gate command/);
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - ? run\n        : echo extra\n`), /not a CI gate command/);
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - run: |\n          echo extra\n`), /not a CI gate command/);
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - run: >-\n          echo\n          extra\n`), /not a CI gate command/);
  });

  it('rejects a gate command that is chained, wrapped or duplicated', () => {
    flagged(mutate(TEST_STEP, '      - run: pnpm test || true\n'), /not a CI gate command/);
    flagged(mutate(TEST_STEP, '      - run: pnpm test; true\n'), /not a CI gate command/);
    flagged(mutate(TEST_STEP, '      - { "run": "pnpm test" }\n      - { "run": "pnpm test" }\n'), /more than once/);
    flagged(mutate(TEST_STEP, ''), /CI does not run: frontend test/);
  });

  it('rejects if, continue-on-error and other fields on a gate step', () => {
    for (const field of ['if: false', "if: ${{ always() }}", 'continue-on-error: true', 'continue-on-error: ${{ true }}', 'shell: bash -c true {0}', 'working-directory: build', 'timeout-minutes: 1', 'id: gate']) {
      flagged(mutate(TEST_STEP, `      - ${field}\n        run: pnpm test\n`), /can skip or weaken a gate/);
      flagged(mutate(TEST_STEP, `      - run: pnpm test\n        ${field}\n`), /can skip or weaken a gate/);
    }
    flagged(mutate(TEST_STEP, '      - { "if": "false", "run": "pnpm test" }\n'), /can skip or weaken a gate/);
    flagged(mutate(TEST_STEP, '      - "continue-on-error": true\n        run: pnpm test\n'), /can skip or weaken a gate/);
  });

  it('rejects environment overrides that skip or weaken a gate', () => {
    for (const goflags of ['-run=NoSuchTest', '-short', '-tags=skip', '-timeout=1m', '-timeout=30m -run=X', '-p=1']) {
      flagged(mutate(TEST_STEP, `${TEST_STEP}        env:\n          GOFLAGS: ${goflags}\n`), /can skip or weaken a gate/);
      flagged(mutate('      GOFLAGS: -timeout=120m\n', `      GOFLAGS: ${goflags}\n`), /GOFLAGS/);
    }
    flagged(mutate('      GOFLAGS: -timeout=120m\n', '      GOFLAGS: -timeout=120m\n      CGO_ENABLED: 0\n'), /env CGO_ENABLED is not allowed/);
    flagged(mutate("  NODE_VERSION: '22'\n", "  NODE_VERSION: '22'\n  GOFLAGS: -run=X\n"), /workflow env GOFLAGS is not allowed/);
    flagged(mutate('\njobs:\n', '\ndefaults:\n  run:\n    shell: bash -c true {0}\njobs:\n'), /workflow key defaults/);
  });

  it('keeps a longer per-package test timeout as the only allowed GOFLAGS', () => {
    expect(workflowProblems(mutate('GOFLAGS: -timeout=120m', 'GOFLAGS: -timeout=90m'), gates)).toEqual([]);
    expect(workflowProblems(mutate('GOFLAGS: -timeout=120m', 'GOFLAGS: -timeout=9m'), gates).join()).toMatch(/GOFLAGS/);
  });

  it('rejects job-level fields that skip, reorder or fan out a gate job', () => {
    for (const field of ['if: false', 'continue-on-error: true', 'needs: go-check', 'strategy:\n      matrix:\n        os: [a]', 'container: alpine', 'services: {}', 'permissions: write-all', 'defaults:\n      run:\n        shell: true', 'outputs: {}']) {
      flagged(mutate('  frontend:\n', `  frontend:\n    ${field}\n`), /job key/);
    }
    flagged(mutate('  frontend:\n', '  "frontend":\n    "if": false\n'), /duplicate|job key|already/i);
  });

  it('rejects anchors, aliases, merge keys and duplicate keys', () => {
    flagged(mutate(TEST_STEP, '      - &gate\n        run: pnpm test\n'), /anchor/);
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - *gate\n`), /alias|anchor|Unresolved/i);
    flagged(mutate(TEST_STEP, '      - <<: {if: false}\n        run: pnpm test\n'), /can skip or weaken a gate/);
    flagged(mutate(TEST_STEP, '      - run: pnpm test\n        run: echo changed\n'), /duplicate|unique|Map keys/i);
  });

  it('rejects steps that are neither a pinned action nor a plain run', () => {
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - uses: ./local-action\n`), /not pinned to a commit/);
    flagged(mutate(TEST_STEP, `${TEST_STEP}      - name: nothing\n`), /neither uses nor run/);
    flagged(mutate('      - run: pnpm exec tsc --noEmit\n', '      - run: pnpm exec tsc --noEmit --skipLibCheck\n'), /not a CI gate command/);
  });

  it('starts every job from a clean checkout on the shared, non-ephemeral runner (#685)', () => {
    // actions/checkout cleans the workspace by default (git clean -ffdx, reset --hard); any checkout
    // input outside the whitelist, such as keeping old files or a different path, is rejected.
    for (const input of ['clean: false', 'path: ../shared', 'set-safe-directory: false']) {
      flagged(mutate('          persist-credentials: false\n', `          persist-credentials: false\n          ${input}\n`), /input (clean|path|set-safe-directory) is not allowed/);
    }
    const checkouts = (parseWorkflow(text).jobs as Record<string, { steps: Json[] }>);
    for (const [jobId, job] of Object.entries(checkouts)) {
      expect(String(job.steps[0].uses), jobId).toMatch(/^actions\/checkout@/);
    }
  });

  it('rejects a gate moved to the wrong order or duplicated across jobs', () => {
    flagged(mutate('      - run: pnpm exec tsc --noEmit\n      - run: pnpm test\n', '      - run: pnpm test\n      - run: pnpm exec tsc --noEmit\n'), /out of dev_test.md §2 order/);
    flagged(mutate('      - run: go vet ./...\n', '      - run: go vet ./...\n      - run: pnpm test\n'), /more than once/);
  });
});

describe('host CI parity with the gates (#86)', () => {
  const gates = devTestGates();
  const entry = read('scripts/host-ci/entry.sh');
  const hostRun = read('scripts/host-ci/host_run.py');
  const runPy = read('scripts/host-ci/run.py');
  const dockerfile = read('Dockerfile.ci');
  const workflow = parseWorkflow(read('.github/workflows/ci.yml'));
  const workflowEnv = workflow.env as Record<string, string>;
  const dev = read('dev_test.md');

  it('runs the whole local gate set including the race gate, not a private list', () => {
    expect(entry).toContain("python3 scripts/verify-local.py --race --force 2>&1 | tee /out/verify.log");
    expect(entry).toContain('module.selected_gates(race=True)');
    // The race gate is placed right after go test, so --race yields every local gate plus the CI-only one;
    // the Actions-only gate repeats tests that go test already ran here.
    const local = verifyLocal();
    const names = [...local.gates.map((gate) => gate.name), local.race.name];
    expect(names.sort()).toEqual(gates.filter((gate) => !gate.actionsOnly).map((gate) => gate.name).sort());
    expect(hostRun).toContain("'command': 'GOFLAGS=-p=4 python3 scripts/verify-local.py --race --force'");
  });

  it('runs the same external-link check that §2 documents for the build gate', () => {
    const build = gates.find((gate) => gate.name === 'frontend build')!;
    const links = build.commands.find((command) => command.startsWith('node '))!;
    expect(entry).toContain(`phase 'external links' ${links}`);
  });

  it('sets only a parallelism GOFLAGS, never a flag that skips or weakens tests', () => {
    const goflags = [...entry.matchAll(/GOFLAGS=(\S+)/g)].map((match) => match[1]);
    expect(goflags).toEqual(['-p=4']);
    for (const flag of goflags) expect(flag).toMatch(/^-p=\d+$/);
  });

  it('reads the toolchain versions from Dockerfile.go-runtime, not from the workflow file (#892, #900)', () => {
    expect(entry).not.toMatch(/\.github|ci\.yml|workflow/);
    expect(entry).toContain('Dockerfile.go-runtime');
    // Run the entry point's own function against the real file: a changed FROM form makes it print nothing,
    // which entry.sh turns into the toolchain exit status 22.
    const definition = /^runtime_version\(\) \{.*\}$/m.exec(entry)?.[0];
    expect(definition, 'entry.sh runtime_version() is missing').toBeDefined();
    const printed = execFileSync('bash', ['-c', `${definition}\nruntime_version node\nruntime_version golang`], { encoding: 'utf8' }).trim().split('\n');
    const runtime = read('Dockerfile.go-runtime');
    const want = [/^FROM node:(\d+(?:\.\d+)*)(?:[-@ ].*)?$/m.exec(runtime)?.[1], /^FROM golang:(\d+(?:\.\d+)*)(?:[-@ ].*)?$/m.exec(runtime)?.[1]];
    expect(want.every(Boolean)).toBe(true);
    expect(printed).toEqual(want);
    // A recipe whose base image has no plain version (latest, a bare digest) prints nothing.
    const scratch = mkdtempSync(join(tmpdir(), 'parity-'));
    try {
      writeFileSync(join(scratch, 'Dockerfile.go-runtime'), 'FROM node:latest AS web-build\nFROM golang@sha256:abc AS build\n');
      const empty = execFileSync('bash', ['-c', `${definition}\nruntime_version node\nruntime_version golang`], { encoding: 'utf8', cwd: scratch });
      expect(empty.trim()).toBe('');
    } finally {
      rmSync(scratch, { recursive: true, force: true });
    }
  });

  it('builds the image from the same Node and Go versions as the runtime image recipe', () => {
    const runtime = read('Dockerfile.go-runtime');
    const node = /^FROM node:(\d+(?:\.\d+)*)(?:[-@ ].*)?$/m.exec(runtime)![1];
    const go = /^FROM golang:(\d+(?:\.\d+)*)(?:[-@ ].*)?$/m.exec(runtime)![1];
    expect(dockerfile).toMatch(new RegExp(`^FROM node:${node.replaceAll('.', '\\.')}-bookworm@sha256:[0-9a-f]{64} AS node$`, 'm'));
    expect(dockerfile).toMatch(new RegExp(`^FROM golang:${go.replaceAll('.', '\\.')}-bookworm@sha256:[0-9a-f]{64}$`, 'm'));
  });

  it('keeps the workflow env versions equal to the runtime image recipe', () => {
    const runtime = read('Dockerfile.go-runtime');
    const node = /^FROM node:(\d+(?:\.\d+)*)(?:[-@ ].*)?$/m.exec(runtime)![1];
    const go = /^FROM golang:(\d+(?:\.\d+)*)(?:[-@ ].*)?$/m.exec(runtime)![1];
    expect(workflowEnv.NODE_VERSION).toBe(node);
    expect(workflowEnv.GO_VERSION).toBe(go);
    for (const key of WORKFLOW_ENV_KEYS) {
      const match = new RegExp(`^  ${key}: '([0-9.]*)'.*$`, 'm').exec(read('.github/workflows/ci.yml'));
      expect(match?.[1], key).toBe(workflowEnv[key]);
    }
  });

  it('keeps the tunable defaults identical in run.py, host_run.py and dev_test.md', () => {
    const pythonDict = (source: string, name: string) => {
      const body = new RegExp(`^${name} = \\{(.+)\\}$`, 'm').exec(source);
      expect(body, name).not.toBeNull();
      return Object.fromEntries([...body![1].matchAll(/'(\w+)': (\d+)/g)].map((match) => [match[1], Number(match[2])]));
    };
    const limits = pythonDict(runPy, 'LIMIT_DEFAULTS');
    expect(pythonDict(hostRun, 'DEFAULTS')).toEqual(limits);
    const start = dev.indexOf('### 主机 CI');
    const section = dev.slice(start, dev.indexOf('\n### ', start + 1));
    expect(section).toContain(`\`MemAvailable\` 至少 ${limits.min_mem_gib} GiB`);
    expect(section).toContain(`各至少 ${limits.min_disk_gib} GiB 空闲`);
    expect(section).toContain(`默认 ${limits.timeout_min} 分钟`);
    expect(section).toContain(`${limits.cpus} CPU、${limits.memory_gib} GiB`);
  });

  it('holds the memory threshold above the container limit by the documented margin', () => {
    const limits = Object.fromEntries([...(/LIMIT_DEFAULTS = \{(.+)\}/.exec(runPy)![1]).matchAll(/'(\w+)': (\d+)/g)].map((m) => [m[1], Number(m[2])]));
    const margin = Number(/^MIN_MEMORY_MARGIN_GIB = (\d+)$/m.exec(hostRun)![1]);
    expect(limits.min_mem_gib).toBeGreaterThanOrEqual(limits.memory_gib + margin);
  });
});

describe('one CI per tree (#957)', () => {
  const runPy = read('scripts/host-ci/run.py');
  const gateScript = read('scripts/release-gate.py');
  // docs/architecture/ holds the implementation details moved out of docs/architecture.md; it stays under the same scan.
  const architectureDetails = readdirSync('docs/architecture').filter((name) => name.endsWith('.md')).sort().map((name) => `docs/architecture/${name}`);
  const docs = ['dev_test.md', 'docs/deployment.md', 'docs/git-delivery.md', 'docs/architecture.md', ...architectureDetails].map((path) => [path, read(path)] as const);

  it('run.py reads the existing host-ci/gates status before running and only --force skips it', () => {
    expect(runPy).toContain("'--force'");
    expect(runPy).toContain('def existing_gates_result(');
    expect(runPy).toContain('def gates_status(');
    expect(runPy).toContain('def same_tree_commits(');
    // The pre-run lookup is guarded by --force and comes before any upload or environment read.
    const main = runPy.slice(runPy.indexOf('def main('));
    expect(main).toMatch(/if not args\.workflows and not args\.force:\s+try:\s+existing = existing_gates_result\(/);
    expect(main.indexOf('existing_gates_result(')).toBeLessThan(main.indexOf('load_environment('));
    expect(main.indexOf('existing_gates_result(')).toBeLessThan(main.indexOf('run_docs_fast_path('));
    // The written status carries the tree.
    expect(runPy).toContain("; tree=");
  });

  it('release-gate.py accepts the same tree for CI evidence and writes the receipt', () => {
    expect(gateScript).toContain('"tree_same"');
    expect(gateScript).toContain('def ci_evidence(');
    expect(gateScript).toContain('"同树"');
    expect(gateScript).toContain('"祖先且无运行产物变化"');
  });

  it('no document lets the reviewer trigger either CI path or says the host CI skips PR heads', () => {
    for (const [path, text] of docs) {
      expect(text, path).not.toMatch(/可手动触发任一|两者都可手动触发|reviewer[^。\n]{0,30}可(手动)?触发任一/);
      expect(text, path).not.toMatch(/对 PR head 不运行|不对 PR head 运行/);
      expect(text, path).not.toMatch(/两条 CI 路径(都)?(并存|保留|都只手动触发)/);
    }
  });

  it('dev_test.md has the CI/CD overview with the seven stages and the fallback chain', () => {
    const dev = read('dev_test.md');
    const start = dev.indexOf('### CI/CD 流程总览');
    expect(start).toBeGreaterThan(-1);
    const overview = dev.slice(start, dev.indexOf('\n### ', start + 1));
    for (const stage of ['①开发中', '②任务收尾', '③dev-test 验收', '④发布候选冻结', '⑤合并版本 PR', '⑥发布门禁', '⑦prod 预准备与激活']) {
      expect(overview, stage).toContain(stage);
    }
    expect(overview).toMatch(/自建 runner 上的 Actions[^\n]*>[^\n]*dev-test 主机 CI[^\n]*>[^\n]*GitHub 托管 runner 上的 Actions/);
    expect(overview).toContain('只能由 reviewer 触发');
    expect(overview).toContain('同一棵树只过一次');
    expect(overview).toMatch(/CodeQL 是 GitHub 默认设置下的自动安全扫描/);
    expect(overview).not.toContain('不计入「CI 次数」');
    expect(overview).toContain('例外由 reviewer 判断并留痕');
    expect(dev).toMatch(/API 读回 `active`/);
  });

  it('the workflow header points at the overview, names the fallback chain and keeps the workflow enabled', () => {
    const header = read('.github/workflows/ci.yml').split('\nname: CI')[0];
    expect(header).toMatch(/fallback 链/);
    expect(header).toMatch(/CI\/CD 流程总览/);
    expect(header).toMatch(/最后兜底/);
    expect(header).toMatch(/active/);
    expect(header).not.toMatch(/可手动触发任一|两者都可手动触发/);
  });
});

describe('host CI driver unit tests (#86, #97)', () => {
  it('pass: OOM, timeout, preflight, lock and limit validation run against a stubbed Docker', () => {
    const output = execFileSync('python3', ['scripts/host-ci/test_host_ci.py'], { encoding: 'utf8', env: { ...process.env, PYTHONDONTWRITEBYTECODE: '1' }, stdio: ['ignore', 'pipe', 'pipe'], timeout: 120_000 });
    expect(output).toBe('');
  }, 130_000);
});
