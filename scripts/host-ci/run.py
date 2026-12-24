#!/usr/bin/env python3
"""Runs the dev_test.md section 2 gates for one exact commit in a clean container on the CI host (#97).

    python3 scripts/host-ci/run.py HEAD          # or any commit-ish; it is resolved to a full SHA

Who and when (#957, dev_test.md section 2): CI is triggered only after a code-review and only by the reviewer, in the release
round, on the release candidate, at best once before a release (P0 changes are the one exception, #1386); development, pushes,
PRs and merges do not run it, and there is no manual diagnosis run (use the narrow local tests). --force and --workflows follow the same rule.

It bundles that commit, uploads the bundle to the host named by the `dev-test` entry of
the untracked environments file, runs `GOFLAGS=-p=4 python3 scripts/verify-local.py --race
--force` plus the external-link check in a one-off container (no network, 4 CPUs, 8 GiB,
no swap, non-root, no capabilities, input bundle read-only) and brings result.json and the
logs back to build/host-ci/<run id>/. Exit status: 0 pass, 1 fail, 70 host resources too
low or fell below the runtime floor mid-run (host_memory_low), 75 every run slot is busy (`slots`, default 1; up to 4 can be
enabled to run in parallel), 2 usage or environment error. The resource preflight
thresholds, the container limits and the timeouts are options (and optional `host_ci`
fields of the environment entry); the host refuses values that would weaken the gate.

With --workflows it instead replays .github/workflows (its workflow_dispatch event, the only trigger ci.yml has) for that
commit with a pinned nektos/act in throwaway containers on the same host, under the same slot lock,
preflight and limits (not a GitHub runner; dev_test.md section 2). After a run, the verdict is written
as a commit status (`host-ci/gates` or `host-ci/workflows`) with the local `gh` login; --no-status skips it.

Docs fast path (#714, #737): when every file changed between merge-base(origin/main, commit) and the commit
ends in .md (generated docs, DOCS_FAST_PATH_EXCLUDED, excluded), the gates mode uploads nothing and starts no
container: on a temporary detached checkout of that commit here it runs the public snapshot scan, `git diff
--check` over that range, the test files that name a changed doc (markdown_read_by_tests) and the fixed
DOCS_FIXED_TESTS (test_docs_claims scans every tracked .md, #893), and writes the
same `host-ci/gates` status, described as docs fast path without the full gates (exit 0 pass, 1 fail).
No merge-base, an empty or unreadable change set, any other file, or a related test that cannot be run here
(scan failure or empty scan, missing toolchain, no known runner, failed install, or a related test that fails here) falls back to the full gates;
--no-docs-fast-path forces them.

Once per tree (#957): before anything starts, the gates mode reads the commit statuses of the target SHA and
stops with exit 0 when `host-ci/gates` is already `success` there, printing that result and its link. It then
looks, among the latest commits of origin/main (merge commits and the PR heads they merge included), for a commit
with the same tree that has a `host-ci/gates` success and reuses that, naming the source SHA; nothing is run and
no status is written for the target. A docs fast path success is reused only for a docs-only target. --force skips
both lookups (a deliberate rerun). A status that cannot be read (no gh, no GitHub origin) only warns and the run
goes on. The status it writes carries `tree=<12 hex digits>` so a reader can see which tree it covers (the lookup
itself compares the git trees of the commits, not this text).

The gate logic is not in this tool: it is `scripts/verify-local.py` plus the image built
from `Dockerfile.ci`. Any other runner can build that same image and run the same entry
point (scripts/host-ci/entry.sh) against the same mounts. This tool is the local / test-host
wrapper around it. See dev_test.md section 2.
"""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time

TOOL_DIR = Path(__file__).resolve().parent
SCRIPTS_DIR = TOOL_DIR.parent
sys.path.insert(0, str(SCRIPTS_DIR))
import local_environments  # noqa: E402

DEFAULT_CI_DIR = '/var/lib/plinth-ci'
# Workflow replay (#86): act is pinned by release tag and by the sha256 of its release tarball
# (checksums.txt of the release); the runner image is pinned by index digest.
ACT_VERSION = 'v0.2.89'
ACT_SHA256 = '0191d6f1f3b716b5c55820032605d05fc3c1cdbf581ebeff655019e5dd1524c0'
RUNNER_IMAGE = 'catthehacker/ubuntu:act-24.04@sha256:c58e2b364da03b0c804c7d660f2ecbedf2f221a382b9baa0b344b0144780ff43'
STATUS_CONTEXTS = {'gates': 'host-ci/gates', 'workflows': 'host-ci/workflows', 'docs': 'host-ci/gates'}
# Docs fast path (#714, #737): a commit whose changes since merge-base(origin/main) are only Markdown skips the
# container and runs, locally, the public snapshot scan, `git diff --check` and the tests that read a changed doc.
# A change to any file below still runs the full gates.
DOCS_BASE_REF = 'refs/remotes/origin/main'
# Generated docs (docs/fake-register.md is rendered from register.json and pinned by a drift test), sorted.
# Docs that tests read are not listed: the fast path finds them and their tests with markdown_read_by_tests.
DOCS_FAST_PATH_EXCLUDED = (
    'docs/fake-register.md',
)
# Always run on the docs fast path (#893): test_docs_claims scans every tracked .md through `git ls-files`, but
# markdown_read_by_tests only sees doc paths written in test sources, so it selects the test only for the few docs
# it names (dev_test.md, AGENTS.md, ...) and misses it for a change to any other doc.
DOCS_FIXED_TESTS = (('python', 'scripts/tests/test_docs_claims.py'),)
# Once per tree (#957): how far back and how many same-tree commits the pre-run lookup reads. A merge commit and the
# head of the PR it merges have the same tree, and both are reachable from origin/main.
GATES_CONTEXT = STATUS_CONTEXTS['gates']
TREE_HISTORY_LIMIT = 200
TREE_STATUS_LOOKUPS = 5
DOCS_STATUS_PREFIX = '纯文档轻量通道'
DOCS_FAST_PATH_LABEL = '纯文档轻量通道，未跑完整门禁'
DOCS_FAST_PATH_TESTS_LABEL = '纯文档轻量通道（含相关测试），未跑完整门禁'
DOCS_CHECK_TIMEOUT_SECONDS = 600
DOCS_TEST_TIMEOUT_SECONDS = 1800
# The scan that maps a doc to the test files reading it (#714 guard, #737 fast path). Only literals with a path
# (`docs/x.md`, `../../docs/x.md`, `repoRoot + "/docs/x.md"`, also as the tail of a longer path) or the bare
# name of a root .md (`AGENTS.md`) count; an unknown name is a fixture.
MD_REFERENCE = re.compile(r'(?<![A-Za-z0-9_.-])((?:\.{1,2}/|/)*(?:[A-Za-z0-9_.-]+/)*[A-Za-z0-9_-][A-Za-z0-9_.-]*\.md)(?![A-Za-z0-9_])')
TEST_SOURCE = re.compile(r'(internal/.+_test\.go|scripts/(?:.+/)?test_[^/]+\.py|scripts/tests/.+|src/__tests__/.+|src/.+\.test\.(?:ts|tsx|js|mjs))$')
SKIPPED_DIRECTORY = re.compile(r'(?:^|/)(?:node_modules|build)/')
# Its .md literals are fixtures of the docs fast path tests; it reads no doc.
SCAN_SKIPPED_FILE = 'scripts/host-ci/test_host_ci.py'
DOCS_TEST_TOOLS = {'go': 'go', 'vitest': 'pnpm'}
# Tunable limits. Precedence: command line, then the optional `host_ci` object of the environment
# entry (same names), then these defaults, which host_run.DEFAULTS repeats (test_host_ci.py keeps them equal).
# The host validates the final values again (host_run.limit_problems).
LIMIT_DEFAULTS = {'cpus': 4, 'memory_gib': 10, 'min_mem_gib': 11, 'min_disk_gib': 10, 'timeout_min': 100, 'build_timeout_min': 40, 'slots': 1, 'min_mem_floor_gib': 2}
# Files that decide the image. The first two come from the tool's own checkout (the
# image definition), the rest from the commit under test (the dependencies it needs).
TOOL_FILES = ('Dockerfile.ci', 'scripts/host-ci/entry.sh')
MANIFEST_FILES = ('package.json', 'pnpm-lock.yaml', 'pnpm-workspace.yaml', 'go.mod', 'go.sum')
SSH_OPTIONS = ['-o', 'BatchMode=yes', '-o', 'ConnectTimeout=15', '-o', 'ServerAliveInterval=30']
SAFE_PATH = re.compile(r'/[A-Za-z0-9_./-]+')


class UsageError(Exception):
    pass


def git(repo, *args, data=False):
    result = subprocess.run(['git', '-C', str(repo), *args], capture_output=True)
    if result.returncode:
        raise UsageError(f"git {' '.join(args[:2])} failed: {result.stderr.decode(errors='replace').strip()[:300]}")
    return result.stdout if data else result.stdout.decode().strip()


def toolchain_inputs(repo, sha):
    """(path, bytes) of every file that decides the image, in a fixed order."""
    files = [(path, (TOOL_DIR.parent.parent / path).read_bytes()) for path in TOOL_FILES]
    for path in MANIFEST_FILES:
        files.append((path, git(repo, 'show', f'{sha}:{path}', data=True)))
    return files


def toolchain_hash(files):
    """12 hex digits naming plinth-ci:<hash>; changes only with the files above."""
    digest = hashlib.sha256()
    for path, content in files:
        digest.update(f'{path}\0{len(content)}\0'.encode())
        digest.update(content)
    return digest.hexdigest()[:12]


def context_tar(files):
    """Deterministic build context holding exactly the hashed files."""
    buffer = io.BytesIO()
    with tarfile.open(fileobj=buffer, mode='w') as archive:
        for path, content in files:
            info = tarfile.TarInfo(path)
            info.size = len(content)
            info.mode = 0o755 if path.endswith('.sh') else 0o644
            archive.addfile(info, io.BytesIO(content))
    return buffer.getvalue()


def load_environment(name):
    path = local_environments.environments_file()
    try:
        document = json.loads(path.read_text())
        environment = document['environments'][name]
    except (OSError, ValueError, KeyError):
        raise UsageError(f'environment {name} is not defined in the untracked environments file '
                         f'(template: deploy/environments.example.json)') from None
    ssh = environment.get('ssh')
    if not isinstance(ssh, str) or not re.fullmatch(r'[a-z_][a-z0-9_-]*@[A-Za-z0-9.-]+', ssh):
        raise UsageError(f'environment {name}: ssh must be user@host')
    host_ci = environment.get('host_ci') or {}
    if not isinstance(host_ci, dict):
        raise UsageError(f'environment {name}: host_ci must be an object')
    ci_dir = host_ci.get('dir', DEFAULT_CI_DIR)
    if not SAFE_PATH.fullmatch(ci_dir) or '..' in ci_dir or ci_dir.rstrip('/') != ci_dir:
        raise UsageError(f'environment {name}: host_ci.dir must be a plain absolute path')
    # The CI root must stay clear of every release root and protected path of every environment on the same
    # host; environments on other hosts may reuse the same path. The one exception is the dedicated `ci`
    # directory inside this environment's own release root (a host that only allows writes under the project
    # directory); the release steps never touch `<root>/ci`.
    own_host = ssh.split('@', 1)[1]
    own_root = (environment.get('root') or '').rstrip('/')
    same_host = [other for other in document['environments'].values() if isinstance(other, dict)
                 and (other is environment or str(other.get('ssh') or '').split('@')[-1] == own_host)]
    taken = [other.get('root') for other in same_host
             if not (other is environment and own_root and ci_dir == own_root + '/ci')]
    taken += [path for other in same_host for path in other.get('protected_paths') or []]
    for used in filter(None, taken):
        used = used.rstrip('/')
        if ci_dir == used or ci_dir.startswith(used + '/') or used.startswith(ci_dir + '/'):
            raise UsageError(f'host_ci.dir overlaps a release root or protected path of {name}; pick a separate directory')
    return ssh, ci_dir, host_ci


def resolve_limits(args, host_ci):
    """Final numeric limits: command line over environment file over defaults; non-numbers are refused."""
    limits = {}
    for key, default in LIMIT_DEFAULTS.items():
        chosen = getattr(args, key)
        if chosen is None:
            chosen = host_ci.get(key, default)
        if isinstance(chosen, bool) or not isinstance(chosen, (int, float)) or chosen != chosen:
            raise UsageError(f'limit {key} must be a number, got {chosen!r}')
        if key in ('slots', 'memory_gib') and chosen != int(chosen):
            raise UsageError(f'limit {key} must be a whole number, got {chosen!r}')
        limits[key] = chosen
    return limits


def ssh_run(target, command, **kwargs):
    return subprocess.run(['ssh', *SSH_OPTIONS, target, command], **kwargs)


def make_bundle(repo, sha, destination):
    ref = f'refs/plinth-host-ci/{sha}'
    git(repo, 'update-ref', ref, sha)
    try:
        git(repo, 'bundle', 'create', str(destination), ref)
    finally:
        subprocess.run(['git', '-C', str(repo), 'update-ref', '-d', ref], capture_output=True)


def upload(target, ci_dir, run_id, stage):
    run_dir = f'{ci_dir}/run/{run_id}'
    # COPYFILE_DISABLE keeps macOS bsdtar from adding AppleDouble/xattr headers the host's GNU tar warns about.
    tar = subprocess.Popen(['tar', '-C', str(stage), '-cf', '-', '.'], stdout=subprocess.PIPE,
                           env={**os.environ, 'COPYFILE_DISABLE': '1'})
    remote = (f'umask 077 && mkdir -p {ci_dir}/run {ci_dir}/results && mkdir {run_dir} && '
              f'tar -xf - -C {run_dir} --no-same-owner')
    outcome = ssh_run(target, remote, stdin=tar.stdout)
    tar.stdout.close()
    if tar.wait() or outcome.returncode:
        raise UsageError('upload to the CI host failed')
    return run_dir


def fetch_results(target, ci_dir, run_id, destination):
    destination.mkdir(parents=True, exist_ok=True)
    remote = ssh_run(target, f'tar -C {ci_dir}/results/{run_id} -cf - .', stdout=subprocess.PIPE)
    extract = subprocess.run(['tar', '-xf', '-', '-C', str(destination)], input=remote.stdout)
    return remote.returncode == 0 and extract.returncode == 0


def is_docs_only(paths):
    """True only for a non-empty change set of Markdown files none of which is in DOCS_FAST_PATH_EXCLUDED (#714)."""
    paths = list(paths)
    return bool(paths) and all(path.endswith('.md') and path not in DOCS_FAST_PATH_EXCLUDED for path in paths)


def docs_change_set(repo, sha):
    """(merge-base, changed paths) of the commit against origin/main; (None, None) when either cannot be told.

    --no-renames lists a renamed file under its old and its new path, so moving code to a .md name still
    shows the code path; -z keeps unusual names unquoted.
    """
    try:
        base = git(repo, 'merge-base', DOCS_BASE_REF, sha)
        listed = git(repo, 'diff', '--name-only', '--no-renames', '-z', base, sha, data=True)
    except UsageError:
        return None, None
    return base, [path for path in listed.decode('utf-8', 'surrogateescape').split('\0') if path]


def docs_check(name, command, cwd, timeout=DOCS_CHECK_TIMEOUT_SECONDS, env=None):
    """One fast-path check as a gate-style record; a timeout or a missing tool is a failure."""
    started = time.monotonic()
    try:
        outcome = subprocess.run(command, cwd=str(cwd), capture_output=True, text=True, timeout=timeout,
                                 env={**os.environ, **env} if env else None)
        code, output = outcome.returncode, (outcome.stdout + outcome.stderr).strip()
    except (OSError, subprocess.TimeoutExpired) as error:
        code, output = None, f'{type(error).__name__}: {error}'
    return {'name': name, 'command': ' '.join(command), 'result': 'pass' if code == 0 else 'fail', 'exit_code': code,
            'seconds': round(time.monotonic() - started, 1), 'output': output[-4000:]}


def markdown_read_by_tests(root, docs=(), skip=SCAN_SKIPPED_FILE):
    """{.md path: test files naming it} over the files tracked in checkout `root`; the single source of the docs fast
    path's test choice (#737) and of its guard test. `docs` adds .md paths that are not tracked there (a doc the
    commit deletes still maps to the tests naming it). `skip` (the host CI tests) is not scanned."""
    listed = subprocess.run(['git', '-C', str(root), 'ls-files', '-z'], check=True, capture_output=True).stdout.decode('utf-8', 'surrogateescape')
    tracked = [path for path in listed.split('\0') if path]
    markdown = sorted({path for path in tracked if path.endswith('.md')} | {path for path in docs if path.endswith('.md')})
    roots = {path for path in markdown if '/' not in path}
    found = {}
    for source in tracked:
        if source == skip or not TEST_SOURCE.match(source) or SKIPPED_DIRECTORY.search(source):
            continue
        path = Path(root) / source
        if not path.is_file():
            continue
        for match in MD_REFERENCE.finditer(path.read_bytes().decode('utf-8', 'replace')):
            name = re.sub(r'^(?:\.{1,2}/|/)+', '', match.group(1))
            hits = [doc for doc in markdown if name == doc or name.endswith('/' + doc)] if '/' in name else [name] * (name in roots)
            for doc in hits:
                found.setdefault(doc, set()).add(source)
    return found


def docs_test_target(source):
    """(runner, target) that runs test file `source`, or None when no runner is known. A Go file runs its whole
    package (a helper in it may serve tests in other files of the package)."""
    if source.endswith('_test.go'):
        return 'go', './' + str(PurePosixPath(source).parent)
    if re.fullmatch(r'(?:.+/)?test_[^/]+\.py', source):
        return 'python', source
    if re.search(r'\.test\.(?:ts|tsx|js|mjs)$', source):
        return 'vitest', source
    return None


def docs_test_command(runner, target):
    if runner == 'go':
        return ['go', 'test', '-count=1', target]
    if runner == 'python':
        path = PurePosixPath(target)
        return [sys.executable, '-m', 'unittest', 'discover', '-s', str(path.parent), '-p', path.name]
    return ['pnpm', 'exec', 'vitest', 'run', target]


class DocsFallback(Exception):
    """The docs fast path cannot vouch for the commit; the full gates run instead."""


def plan_docs_tests(checkout, paths):
    """({changed doc: test files naming it}, sorted unique (runner, target)) for the commit checked out at
    `checkout`; raises DocsFallback whenever a related test could not be run here."""
    try:
        found = markdown_read_by_tests(checkout, docs=paths)
    except (OSError, subprocess.SubprocessError) as error:
        raise DocsFallback(f'the doc-to-test scan failed: {error}') from None
    if not found:
        raise DocsFallback('the doc-to-test scan found no doc that a test reads')
    related = {doc: sorted(found[doc]) for doc in paths if doc in found}
    targets = set()
    for source in sorted({source for sources in related.values() for source in sources}):
        if not (checkout / source).is_file():
            raise DocsFallback(f'test file {source} is not in the commit')
        target = docs_test_target(source)
        if target is None:
            raise DocsFallback(f'no runner is known for test file {source}')
        targets.add(target)
    for runner, target in DOCS_FIXED_TESTS:
        if not (checkout / target).is_file():
            raise DocsFallback(f'test file {target} is not in the commit')
        targets.add((runner, target))
    for runner in sorted({runner for runner, _ in targets}):
        tool = DOCS_TEST_TOOLS.get(runner)
        if tool and not shutil.which(tool):
            raise DocsFallback(f'{tool} is not installed here (needed for the {runner} tests)')
    return related, sorted(targets)


def prepare_docs_checkout(repo, sha, checkout, paths):
    """Detached checkout of `sha` at `checkout` (no hooks), the related tests and their dependencies."""
    hooks = checkout.parent / 'no-hooks'
    hooks.mkdir(exist_ok=True)
    try:
        git(repo, '-c', f'core.hooksPath={hooks}', 'worktree', 'add', '--detach', '--quiet', str(checkout), sha)
    except UsageError as error:
        raise DocsFallback(f'cannot check out the commit: {error}') from None
    related, targets = plan_docs_tests(checkout, paths)
    if any(runner == 'vitest' for runner, _ in targets):
        install = docs_check('pnpm install', ['pnpm', 'install', '--frozen-lockfile'], checkout)
        if install['result'] != 'pass':
            raise DocsFallback(f"pnpm install --frozen-lockfile failed (exit {install['exit_code']}): {install['output'][-300:]}")
    return related, targets


def run_docs_fast_path(repo, sha, tree, base, paths, args):
    """Public snapshot scan of the exact commit, `git diff --check` over merge-base..commit and the tests reading a
    changed doc, on a temporary checkout here, no host. None (before any result or status) means: run the full gates."""
    started = time.monotonic()
    scratch = Path(tempfile.mkdtemp(prefix='plinth-docs-fast-path.'))
    checkout = scratch / 'checkout'
    try:
        try:
            related, targets = prepare_docs_checkout(repo, sha, checkout, paths)
        except DocsFallback as error:
            print(f'[host-ci] docs fast path not usable, running the full gates: {error}', flush=True)
            return None
        label = DOCS_FAST_PATH_TESTS_LABEL if targets else DOCS_FAST_PATH_LABEL
        run_id = f"{time.strftime('%Y%m%dT%H%M%SZ', time.gmtime())}-{sha[:12]}-{os.urandom(2).hex()}"
        out = (Path(args.out) if args.out else TOOL_DIR.parent.parent / 'build' / 'host-ci') / run_id
        print(f'[host-ci] {run_id}: commit {sha}: {len(paths)} Markdown file(s) changed since merge-base {base[:12]}, '
              f'{len(targets)} related test target(s); {label} (docs fast path, the full gates are NOT run; '
              f'--no-docs-fast-path forces them)', flush=True)
        checks = [docs_check('public snapshot', [sys.executable, str(repo / 'scripts' / 'make-public-snapshot.py'), 'check', '--rev', sha], repo),
                  docs_check('git diff --check', ['git', '-C', str(repo), 'diff', '--check', base, sha], repo)]
        for runner, target in targets:
            checks.append(docs_check(f'test {target}', docs_test_command(runner, target), checkout,
                                     timeout=DOCS_TEST_TIMEOUT_SECONDS, env={'PYTHONDONTWRITEBYTECODE': '1'}))
        # The two checks above are deterministic, so their failure is the verdict. A related test that fails here is not:
        # it ran on this machine's toolchain and tools, not in the clean container, and some tests depend on both (for example
        # the pnpm store), so it may fail for the machine and not for the commit. It writes no status; the
        # full gates, which run in the container, decide.
        failed_tests = [check for check in checks if check['name'].startswith('test ') and check['result'] != 'pass']
        if failed_tests and all(check['result'] == 'pass' for check in checks if not check['name'].startswith('test ')):
            for check in failed_tests:
                print(f"[host-ci] {check['name']} failed here (exit {check['exit_code']}); output:\n{check['output']}", file=sys.stderr)
            print('[host-ci] docs fast path: a related test failed on this machine, which cannot tell the commit from the '
                  'machine; running the full gates (clean container) to decide', flush=True)
            return None
        reasons = [f"check {check['name']}: fail" for check in checks if check['result'] != 'pass']
        result = {'mode': 'docs', 'sha': sha, 'tree': tree, 'verdict': 'fail' if reasons else 'pass', 'reasons': reasons,
                  'docs_fast_path': {'base': base, 'base_ref': DOCS_BASE_REF, 'files': paths, 'tests': related,
                                     'targets': [target for _, target in targets], 'checks': checks},
                  'total_seconds': round(time.monotonic() - started, 1)}
        out.mkdir(parents=True, exist_ok=True)
        (out / 'result.json').write_text(json.dumps(result, indent=2, ensure_ascii=False) + '\n')
        for check in checks:
            if check['result'] != 'pass' and check['output']:
                print(f"[host-ci] {check['name']} output:\n{check['output']}", file=sys.stderr)
        print(summarize(result))
        print(f'results: {out}')
        if not args.no_status:
            write_status(repo, sha, result, args.target_url)
        return 0 if not reasons else 1
    finally:
        subprocess.run(['git', '-C', str(repo), 'worktree', 'remove', '--force', str(checkout)], capture_output=True)
        shutil.rmtree(scratch, ignore_errors=True)
        subprocess.run(['git', '-C', str(repo), 'worktree', 'prune'], capture_output=True)


def summarize(result):
    attempt = (result.get('attempts') or [{}])[-1]
    entry = attempt.get('entry') or {}
    lines = [f"verdict: {result.get('verdict', '?').upper()}  sha {result['sha'][:12]}  tree {result['tree'][:12]}"]
    if result.get('mode') == 'docs':
        report = result.get('docs_fast_path') or {}
        label = DOCS_FAST_PATH_TESTS_LABEL if report.get('targets') else DOCS_FAST_PATH_LABEL
        lines.append(f"  {label}: {len(report.get('files') or [])} file(s) since {(report.get('base') or '?')[:12]}, "
                     f"{len(report.get('targets') or [])} related test target(s)")
        for check in report.get('checks') or []:
            lines.append(f"  {check['name']:<20} {check['result']:<8} {check['seconds']:.1f}s")
        lines.extend(f'  reason: {reason}' for reason in result.get('reasons') or [])
        return '\n'.join(lines)
    if result.get('mode') == 'workflows':
        report = result.get('workflows') or {}
        lines.append(f"  act {report.get('act_version', '?')}  runner image {(report.get('runner_image') or '-')[:60]}")
        for event in report.get('events') or []:
            lines.append(f"  {event['event']:<14} {event['seconds']:.0f}s  exit {event['exit_code']}  peak memory {event.get('peak_memory_bytes', 0) / (1 << 30):.1f} GiB")
            for job in event['jobs']:
                lines.append(f"    {job['name']:<20} {job['result']}")
        lines.append(f"  total {result.get('total_seconds', '?')}s  peak memory {report.get('peak_memory_bytes', 0) / (1 << 30):.1f} GiB")
        lines.extend(f'  reason: {reason}' for reason in result.get('reasons') or [])
        return '\n'.join(lines)
    for gate in entry.get('gates') or []:
        seconds = f"{gate['seconds']:.1f}s" if 'seconds' in gate else '-'
        lines.append(f"  {gate['name']:<20} {gate['result']:<8} {seconds}")
    cgroup = entry.get('cgroup') or {}
    peak = cgroup.get('memory_peak_bytes')
    host_peak = result.get('memory_peak_bytes')
    lines.append(f"  total {result.get('total_seconds', '?')}s  attempts {len(result.get('attempts') or [])}  "
                 f"image {(result.get('image') or {}).get('name', '-')}"
                 f"{' (built)' if (result.get('image') or {}).get('built') else ''}  "
                 f"peak memory {peak / (1 << 30):.1f} GiB  OOM {attempt.get('oom_killed')}  "
                 f"oom_kill {cgroup.get('oom_kill')}  exit {attempt.get('container_exit_code')}" if peak is not None else
                 f"  total {result.get('total_seconds', '?')}s  exit {attempt.get('container_exit_code')}")
    if host_peak is not None or result.get('slot') is not None:
        floor = result.get('mem_available_min_bytes')
        lines.append(f"  slot {result.get('slot', '?')}  host-sampled peak memory "
                     f"{'-' if host_peak is None else f'{host_peak / (1 << 30):.1f} GiB'}  host MemAvailable min "
                     f"{'-' if floor is None else f'{floor / (1 << 30):.1f} GiB'}")
    for reason in result.get('reasons') or []:
        lines.append(f'  reason: {reason}')
    return '\n'.join(lines)


def repo_slug(repo):
    url = git(repo, 'remote', 'get-url', 'origin')
    match = re.search(r'github\.com[:/]([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?$', url)
    if not match:
        raise UsageError('origin is not a github.com remote; cannot name the repository')
    return match.group(1)


def status_of(result):
    """(state, description) for a commit status, or None when the run says nothing about the commit."""
    verdict = result.get('verdict')
    if verdict not in ('pass', 'fail'):
        return None
    state = 'success' if verdict == 'pass' else 'failure'
    if result.get('mode') == 'workflows':
        report = result.get('workflows') or {}
        jobs = [job for event in report.get('events') or [] for job in event['jobs']]
        passed = sum(job['result'] == 'success' for job in jobs)
        scope = f" (only job {report['filter_job']})" if report.get('filter_job') else ''
        text = f"{passed}/{len(jobs)} workflow jobs passed in {len(report.get('events') or [])} events{scope}, act {report.get('act_pinned', '?')}"
    elif result.get('mode') == 'docs':
        # The label leads so that truncation can never drop it: this status is not a full gate run.
        report = result.get('docs_fast_path') or {}
        checks = report.get('checks') or []
        passed = sum(check['result'] == 'pass' for check in checks)
        targets = report.get('targets') or []
        if targets:
            text = f'{DOCS_FAST_PATH_TESTS_LABEL}: {passed}/{len(checks)} checks passed (public snapshot, git diff --check, {len(targets)} test targets)'
        else:
            text = f'{DOCS_FAST_PATH_LABEL}: {passed}/{len(checks)} checks passed (public snapshot, git diff --check)'
    else:
        entry = (result.get('attempts') or [{}])[-1].get('entry') or {}
        gates = [gate for gate in entry.get('gates') or [] if gate['name'] != 'external links']
        passed = sum(gate['result'] == 'pass' for gate in gates)
        text = f'{passed}/{len(gates)} gates passed (verify-local --race, clean container)'
    if state == 'failure' and result.get('reasons'):
        text += f"; {result['reasons'][0]}"
    # The tree goes last and is never cut, so a reader can see which tree the status covers (#957); the pre-run lookup
    # compares the git trees of the commits, not this text.
    suffix = f"; tree={result['tree'][:12]}" if result.get('tree') else ''
    return state, text[:140 - len(suffix)] + suffix


def gates_status(slug, sha, repo):
    """The newest `host-ci/gates` commit status of `sha` as {state, description, target_url}, None when it has none.
    UsageError when gh cannot read it. Tests replace this function; nothing else here talks to GitHub for reading."""
    try:
        read = subprocess.run(['gh', 'api', f'repos/{slug}/commits/{sha}/statuses?per_page=100'],
                              capture_output=True, text=True, cwd=str(repo), timeout=60)
    except (OSError, subprocess.TimeoutExpired) as error:
        raise UsageError(f'gh api failed: {type(error).__name__}') from None
    if read.returncode:
        raise UsageError(f'gh api failed: {read.stderr.strip()[:200]}')
    try:
        listing = json.loads(read.stdout)
    except ValueError:
        raise UsageError('gh api returned unreadable JSON') from None
    for item in listing if isinstance(listing, list) else []:  # GitHub lists the newest status first
        if isinstance(item, dict) and item.get('context') == GATES_CONTEXT:
            return {'state': item.get('state'), 'description': item.get('description') or '',
                    'target_url': item.get('target_url') or ''}
    return None


def same_tree_commits(repo, sha, tree):
    """Up to TREE_STATUS_LOOKUPS commits other than `sha` with `tree` among the newest TREE_HISTORY_LIMIT of origin/main."""
    try:
        listed = git(repo, 'log', f'-n{TREE_HISTORY_LIMIT}', '--format=%H %T', DOCS_BASE_REF)
    except UsageError:
        return []
    found = [commit for commit, _, other in (line.partition(' ') for line in listed.splitlines())
             if other == tree and commit != sha]
    return found[:TREE_STATUS_LOOKUPS]


def existing_gates_result(repo, sha, tree, docs_only):
    """(basis, source sha, status, slug) of a passing `host-ci/gates` that already covers `sha`, else None. basis is
    'sha' (success on the commit itself) or 'tree' (success on a commit with the same tree, #957). A recorded failure on the
    commit itself is not overridden: it is run again. A docs fast path success only stands for a docs-only target."""
    slug = repo_slug(repo)

    def covers(status):
        return status['state'] == 'success' and (docs_only or not status['description'].startswith(DOCS_STATUS_PREFIX))

    own = gates_status(slug, sha, repo)
    if own and covers(own):
        return 'sha', sha, own, slug
    # A failure is run again and not overridden by the tree. A docs fast path success never ran the full gates, so when
    # they are wanted (--no-docs-fast-path, or the commit is no longer docs-only) it does not count, but a full gates
    # success on a commit with the same tree still does (once per tree).
    if own and own['state'] in ('failure', 'error'):
        return None
    for commit in same_tree_commits(repo, sha, tree):
        status = gates_status(slug, commit, repo)
        if status and covers(status):
            return 'tree', commit, status, slug
    return None


def print_existing_result(existing, sha, tree):
    basis, source, status, slug = existing
    link = status['target_url'] or f'https://github.com/{slug}/commit/{source}'
    if basis == 'sha':
        print(f'[host-ci] {GATES_CONTEXT} is already success on {sha}: {status["description"]}')
    else:
        print(f'[host-ci] tree {tree[:12]} of {sha} already passed: {GATES_CONTEXT} is success on {source} '
              f'(same tree; reused, no status is written for {sha[:12]}): {status["description"]}')
    print(f'[host-ci] result: {link}')
    print('[host-ci] nothing was run; --force runs the gates again (a deliberate rerun)')


def write_status(repo, sha, result, target_url=None):
    """Commit status through the local gh login (no token from project files); never touches branch protection."""
    outcome = status_of(result)
    if outcome is None:
        print('[host-ci] no commit status written (the run did not reach a pass/fail verdict)')
        return False
    state, description = outcome
    context = STATUS_CONTEXTS[result.get('mode') or 'gates']
    command = ['gh', 'api', '-X', 'POST', f'repos/{repo_slug(repo)}/statuses/{sha}',
               '-f', f'state={state}', '-f', f'context={context}', '-f', f'description={description}']
    if target_url:
        command += ['-f', f'target_url={target_url}']
    written = subprocess.run(command, capture_output=True, text=True, cwd=str(repo))
    if written.returncode:
        print(f'[host-ci] could not write the commit status: {written.stderr.strip()[:300]}', file=sys.stderr)
        return False
    print(f'[host-ci] commit status {context} = {state} on {sha[:12]}: {description}')
    return True


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument('ref', nargs='?', default='HEAD', help='commit-ish to check (default HEAD)')
    parser.add_argument('--repo', default=str(TOOL_DIR.parent.parent), help='repository holding the commit (default: this checkout)')
    parser.add_argument('--env', default='dev-test', help='environment name in the untracked environments file')
    parser.add_argument('--out', default=None, help='where results are stored (default: build/host-ci)')
    parser.add_argument('--timeout-min', type=float, default=None, help=f"container timeout in minutes (default {LIMIT_DEFAULTS['timeout_min']})")
    parser.add_argument('--min-mem-gib', type=float, default=None, help=f"host preflight: required MemAvailable in GiB (default {LIMIT_DEFAULTS['min_mem_gib']}: the {LIMIT_DEFAULTS['memory_gib']} GiB container limit plus margin, and the headroom other running host-ci containers may still claim is added)")
    parser.add_argument('--min-disk-gib', type=float, default=None, help=f"host preflight: free GiB on the CI directory and Docker root disks (default {LIMIT_DEFAULTS['min_disk_gib']})")
    parser.add_argument('--memory-gib', type=int, default=None, help=f"container memory and swap limit in GiB (default {LIMIT_DEFAULTS['memory_gib']})")
    parser.add_argument('--cpus', type=float, default=None, help=f"container CPU limit (default {LIMIT_DEFAULTS['cpus']})")
    parser.add_argument('--build-timeout-min', type=float, default=None, help=f"image build timeout in minutes (default {LIMIT_DEFAULTS['build_timeout_min']})")
    parser.add_argument('--slots', type=int, default=None, help=f"parallel run slots on the host, 1-4 (default {LIMIT_DEFAULTS['slots']}: parallel runs are opt-in)")
    parser.add_argument('--min-mem-floor-gib', type=float, default=None, help=f"runtime guard: the container is killed when host MemAvailable falls below this many GiB (default {LIMIT_DEFAULTS['min_mem_floor_gib']})")
    parser.add_argument('--workflows', action='store_true', help='replay .github/workflows (the workflow_dispatch event) with pinned act instead of the gate image')
    parser.add_argument('--act-job', default='', help='with --workflows: only this job (the status says so)')
    parser.add_argument('--no-docs-fast-path', action='store_true', help='run the full gates even when only Markdown changed since merge-base(origin/main)')
    parser.add_argument('--force', action='store_true', help='gates mode: run even though the commit or a commit with the same tree already has a host-ci/gates success')
    parser.add_argument('--no-status', action='store_true', help='do not write the commit status')
    parser.add_argument('--target-url', default=None, help='target_url of the commit status (default none)')
    parser.add_argument('--print-image-tag', action='store_true', help='print plinth-ci:<hash> for the commit and exit')
    args = parser.parse_args(argv)
    if args.act_job and not args.workflows:
        parser.error('--act-job only applies with --workflows')
    # The job id goes into the remote shell command; host_run.py accepts the same set only (its ACT_JOB).
    # A leading dash would be read as an option by host_run.py or act.
    if args.act_job and not re.fullmatch(r'[A-Za-z_][A-Za-z0-9_-]*', args.act_job):
        parser.error('--act-job takes a job id (a letter or _, then letters, digits, _ and -)')
    repo = Path(args.repo).resolve()
    try:
        sha = git(repo, 'rev-parse', '--verify', f'{args.ref}^{{commit}}')
        tree = git(repo, 'rev-parse', f'{sha}^{{tree}}')
        if args.print_image_tag:
            print(f'plinth-ci:{toolchain_hash(toolchain_inputs(repo, sha))}')
            return 0
        if args.ref == 'HEAD' and git(repo, 'status', '--porcelain', '--untracked-files=no'):
            print('warning: uncommitted changes are not part of HEAD and are not tested', file=sys.stderr)
        base, paths = (None, None) if args.workflows or args.no_docs_fast_path else docs_change_set(repo, sha)
        docs_only = bool(base and paths is not None and is_docs_only(paths))
        # Once per tree (#957): an existing host-ci/gates success on this commit or on one with the same tree ends the run.
        if not args.workflows and not args.force:
            try:
                existing = existing_gates_result(repo, sha, tree, docs_only)
            except (UsageError, OSError) as error:
                existing = None
                print(f'[host-ci] could not read the existing host-ci/gates statuses, running anyway: {error}', file=sys.stderr)
            if existing:
                print_existing_result(existing, sha, tree)
                return 0
        # Decided before the environment file is read, so a docs-only commit needs neither it nor the host.
        if not args.workflows and not args.no_docs_fast_path:
            if docs_only:
                resolve_limits(args, {})  # the limit options are still validated, though nothing uses them here
                code = run_docs_fast_path(repo, sha, tree, base, paths, args)
                if code is not None:
                    return code
        files = toolchain_inputs(repo, sha)
        tag = toolchain_hash(files)
        target, ci_dir, host_ci = load_environment(args.env)
        limits = resolve_limits(args, host_ci)
        # Resolved before the upload, so a non-GitHub origin leaves nothing behind on the host.
        slug = repo_slug(repo) if args.workflows else None
        run_id = f"{time.strftime('%Y%m%dT%H%M%SZ', time.gmtime())}-{sha[:12]}-{os.urandom(2).hex()}"
        out = Path(args.out) if args.out else TOOL_DIR.parent.parent / 'build' / 'host-ci'
        print(f'[host-ci] {run_id}: commit {sha}, image plinth-ci:{tag}', flush=True)
        with tempfile.TemporaryDirectory(prefix='plinth-host-ci.') as stage_name:
            stage = Path(stage_name)
            make_bundle(repo, sha, stage / 'source.bundle')
            (stage / 'context.tar').write_bytes(context_tar(files))
            (stage / 'host_run.py').write_bytes((TOOL_DIR / 'host_run.py').read_bytes())
            run_dir = upload(target, ci_dir, run_id, stage)
        command = (f'python3 -I {run_dir}/host_run.py --root {ci_dir} --run-id {run_id} --sha {sha} --tree {tree} '
                   f'--image-tag {tag} --timeout-min {limits["timeout_min"]:g} --min-mem-gib {limits["min_mem_gib"]:g} '
                   f'--min-disk-gib {limits["min_disk_gib"]:g} --memory-gib {limits["memory_gib"]:g} '
                   f'--cpus {limits["cpus"]:g} --build-timeout-min {limits["build_timeout_min"]:g} --slots {limits["slots"]:g} '
                   f'--min-mem-floor-gib {limits["min_mem_floor_gib"]:g}')
        if args.workflows:
            command += (f' --mode workflows --act-version {ACT_VERSION} --act-sha256 {ACT_SHA256} --runner-image {RUNNER_IMAGE}'
                        f' --repo-slug {slug}' + (f' --act-job {args.act_job}' if args.act_job else ''))
        # The open stdin pipe tells host_run.py that this client is alive; it stops the run when it closes.
        remote = subprocess.Popen(['ssh', *SSH_OPTIONS, target, command], stdin=subprocess.PIPE)
        try:
            code = remote.wait()
        finally:
            remote.stdin.close()
        if code == 255:
            print('[host-ci] the SSH connection failed or dropped; the host cleans up after itself', file=sys.stderr)
            return 1
        if code == 75:
            return code
        if fetch_results(target, ci_dir, run_id, out / run_id):
            result = json.loads((out / run_id / 'result.json').read_text())
            print(summarize(result))
            print(f'results: {out / run_id}')
            if not args.no_status and result.get('sha') == sha:
                write_status(repo, sha, result, args.target_url)
        else:
            print('[host-ci] could not fetch the result files', file=sys.stderr)
        return code
    except UsageError as error:
        print(f'run.py: {error}', file=sys.stderr)
        return 2


if __name__ == '__main__':
    sys.exit(main())
