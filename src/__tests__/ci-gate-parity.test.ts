import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { describe, expect, it } from 'vitest';

/**
 * 门禁对齐守门（#257，#892 起仓库不再有 CI 工作流）。dev_test.md §2「自动化门禁项」是门禁的唯一真源：
 * 每项写明门禁名「…」与执行位置（默认 / `--race` 加跑）。这里要求：
 * - 本地入口（scripts/verify-local.py）默认集合 GATES 的门禁名与顺序等于标为默认的各项，
 *   --race 加跑的 RACE_GATE 等于唯一标为 `--race` 加跑的一项；
 * - 本地入口与 §2 的命令参数一致（#86）：本地命令只能比 §2 多出已登记的放宽项（单包超时、关闭增量、
 *   丢弃构建产物），环境变量一致；
 * - 主机 CI（scripts/host-ci）跑完整的 `verify-local.py --race --force`，其 GOFLAGS 不得带入跳过或削弱测试的开关；
 *   Node/Go 版本取自 Dockerfile.go-runtime（实际运行镜像的基础镜像），与 Dockerfile.ci 一致；
 * - 主机 CI 驱动的离线单测（scripts/host-ci/test_host_ci.py）随本文件运行。
 * 其余检查只依赖这些文件现有的固定写法；写法变了先改这里的解析。
 */
const read = (path: string) => readFileSync(path, 'utf8');

const GATE_COMMAND = /^(?:pnpm |node |go |python3 |[A-Z_]+=|bash scripts\/)/;
/** The placement label after each gate name: the default `verify-local.py` run, or only with `--race`. */
const PLACEMENTS = { 默认: { local: true }, '`--race` 加跑': { local: false } };

interface Gate {
  name: string;
  local: boolean;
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

describe('local gate parity with dev_test.md §2', () => {
  const gates = devTestGates();

  it('dev_test.md §2 names every gate once, with commands and a placement', () => {
    expect(gates.length).toBeGreaterThan(0);
    gates.forEach((gate) => expect(gate.commands.length, gate.name).toBeGreaterThan(0));
    expect(new Set(gates.map((gate) => gate.name)).size).toBe(gates.length);
  });

  it('the default local run is exactly the gates marked default; --race adds the one marked --race', () => {
    const local = verifyLocal();
    expect(local.gates.map((gate) => gate.name)).toEqual(gates.filter((gate) => gate.local).map((gate) => gate.name));
    expect([local.race.name]).toEqual(gates.filter((gate) => !gate.local).map((gate) => gate.name));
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

  it('pins pnpm to the packageManager version in the Dockerfile', () => {
    const packageManager = /"packageManager": "pnpm@([0-9.]+)"/.exec(read('package.json'))![1];
    const dockerfile = /^ARG PNPM_VERSION=([0-9.]+)$/m.exec(read('Dockerfile.go-runtime'))![1];
    expect(dockerfile).toEqual(packageManager);
  });
});

describe('host CI parity with the gates (#86)', () => {
  const gates = devTestGates();
  const entry = read('scripts/host-ci/entry.sh');
  const hostRun = read('scripts/host-ci/host_run.py');
  const runPy = read('scripts/host-ci/run.py');
  const dockerfile = read('Dockerfile.ci');
  const dev = read('dev_test.md');

  it('runs the whole local gate set including the race gate, not a private list', () => {
    expect(entry).toContain("python3 scripts/verify-local.py --race --force 2>&1 | tee /out/verify.log");
    expect(entry).toContain('module.selected_gates(race=True)');
    // The race gate is placed right after go test, so --race yields every default gate plus the race one.
    const local = verifyLocal();
    const names = [...local.gates.map((gate) => gate.name), local.race.name];
    expect(names.sort()).toEqual(gates.map((gate) => gate.name).sort());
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

  it('reads the toolchain versions from Dockerfile.go-runtime, not from a workflow file (#892)', () => {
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

describe('host CI driver unit tests (#86, #97)', () => {
  it('pass: OOM, timeout, preflight, lock and limit validation run against a stubbed Docker', () => {
    const output = execFileSync('python3', ['scripts/host-ci/test_host_ci.py'], { encoding: 'utf8', env: { ...process.env, PYTHONDONTWRITEBYTECODE: '1' }, stdio: ['ignore', 'pipe', 'pipe'], timeout: 120_000 });
    expect(output).toBe('');
  }, 130_000);
});
