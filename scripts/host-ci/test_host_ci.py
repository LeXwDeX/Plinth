"""Offline checks of the host CI driver (#97, #86): python3 scripts/host-ci/test_host_ci.py

No SSH, Docker or network: Docker, the container child process and the host files are stubbed, so the
OOM, timeout, preflight and lock paths run as regressions. This is the dev_test.md section 2 gate
"host ci test". The end-to-end proof is still a real run on the CI host.
"""
import argparse
import contextlib
import importlib.util
import io
import json
import os
import re
from pathlib import Path
import subprocess
import tarfile
import tempfile
import threading
import unittest
from unittest import mock

HERE = Path(__file__).resolve().parent


def load(name):
    spec = importlib.util.spec_from_file_location(name, HERE / f'{name}.py')
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


run = load('run')
host_run = load('host_run')
DEFAULT_MEMORY_GIB = host_run.DEFAULTS['memory_gib']
DEFAULT_MIN_MEM_GIB = host_run.DEFAULTS['min_mem_gib']


class ToolchainHash(unittest.TestCase):
    FILES = [('a', b'one'), ('b', b'two')]

    def test_stable_and_twelve_hex_digits(self):
        self.assertEqual(run.toolchain_hash(self.FILES), run.toolchain_hash(list(self.FILES)))
        self.assertRegex(run.toolchain_hash(self.FILES), r'^[0-9a-f]{12}$')

    def test_any_change_of_name_or_content_changes_the_tag(self):
        base = run.toolchain_hash(self.FILES)
        self.assertNotEqual(base, run.toolchain_hash([('a', b'one'), ('b', b'twp')]))
        self.assertNotEqual(base, run.toolchain_hash([('a', b'one'), ('c', b'two')]))
        # Moving bytes between neighbours must not collide.
        self.assertNotEqual(run.toolchain_hash([('a', b'on'), ('b', b'etwo')]), base)

    def test_context_tar_holds_exactly_the_hashed_files(self):
        with tarfile.open(fileobj=io.BytesIO(run.context_tar(self.FILES))) as archive:
            self.assertEqual([m.name for m in archive.getmembers()], ['a', 'b'])
            self.assertEqual(archive.extractfile('b').read(), b'two')
        self.assertEqual(run.context_tar(self.FILES), run.context_tar(self.FILES))

    def test_image_inputs_are_the_documented_files(self):
        self.assertEqual(run.TOOL_FILES, ('Dockerfile.ci', 'scripts/host-ci/entry.sh'))
        self.assertEqual(run.MANIFEST_FILES, ('package.json', 'pnpm-lock.yaml', 'pnpm-workspace.yaml', 'go.mod', 'go.sum'))
        dockerfile = (HERE.parent.parent / 'Dockerfile.ci').read_text()
        for path in run.MANIFEST_FILES:
            self.assertIn(path, dockerfile, f'{path} decides the image tag but the Dockerfile does not copy it')


class EnvironmentLookup(unittest.TestCase):
    def load(self, environments):
        with tempfile.NamedTemporaryFile('w', suffix='.json') as handle:
            json.dump({'environments': environments}, handle)
            handle.flush()
            with mock.patch.object(run.local_environments, 'environments_file', return_value=Path(handle.name)):
                return run.load_environment('dev-test')

    def test_default_directory_is_separate_from_the_release_root(self):
        target, directory, host_ci = self.load({'dev-test': {'ssh': 'root@host.example', 'root': '/srv/plinth'}})
        self.assertEqual((target, directory, host_ci), ('root@host.example', run.DEFAULT_CI_DIR, {}))

    def test_directory_overlapping_a_release_root_or_protected_path_is_refused(self):
        for configured in ('/srv/plinth', '/srv/plinth/app/ci', '/srv/plinth/cid', '/srv', '/data/other', '/srv/other/ci'):
            with self.subTest(configured), self.assertRaises(run.UsageError):
                self.load({'dev-test': {'ssh': 'root@host.example', 'root': '/srv/plinth', 'protected_paths': ['/data/other'],
                                        'host_ci': {'dir': configured}},
                           'candidate': {'ssh': 'deploy@host.example', 'root': '/srv/other'}})

    def test_release_roots_on_another_host_do_not_block_the_directory(self):
        _, directory, _ = self.load({'dev-test': {'ssh': 'root@host.example', 'root': '/srv/plinth', 'host_ci': {'dir': '/srv/plinth/ci'}},
                                     'prod': {'ssh': 'root@other.example', 'root': '/srv/plinth',
                                              'protected_paths': ['/srv/plinth/ci']}})
        self.assertEqual(directory, '/srv/plinth/ci')

    def test_the_ci_directory_inside_the_own_release_root_is_allowed(self):
        _, directory, _ = self.load({'dev-test': {'ssh': 'root@host.example', 'root': '/srv/plinth', 'host_ci': {'dir': '/srv/plinth/ci'}}})
        self.assertEqual(directory, '/srv/plinth/ci')
        with self.assertRaises(run.UsageError):
            self.load({'dev-test': {'ssh': 'root@host.example', 'root': '/srv/plinth', 'protected_paths': ['/srv/plinth/ci'],
                                    'host_ci': {'dir': '/srv/plinth/ci'}}})

    def test_unsafe_directory_text_is_refused(self):
        for configured in ('relative', '/a/../b', '/a b', '/a;rm', '/trailing/'):
            with self.subTest(configured), self.assertRaises(run.UsageError):
                self.load({'dev-test': {'ssh': 'root@host.example', 'root': '/srv/plinth', 'host_ci': {'dir': configured}}})


class Limits(unittest.TestCase):
    """The preflight thresholds and timeouts are configurable and validated (#86)."""

    def args(self, **given):
        values = {key: None for key in run.LIMIT_DEFAULTS}
        values.update(given)
        return argparse.Namespace(**values)

    def test_the_two_copies_of_the_defaults_agree(self):
        self.assertEqual(run.LIMIT_DEFAULTS, host_run.DEFAULTS)

    def test_command_line_beats_environment_file_beats_default(self):
        self.assertEqual(run.resolve_limits(self.args(), {}), run.LIMIT_DEFAULTS)
        self.assertEqual(run.resolve_limits(self.args(), {'min_mem_gib': 20, 'timeout_min': 30})['min_mem_gib'], 20)
        limits = run.resolve_limits(self.args(min_mem_gib=18), {'min_mem_gib': 20, 'timeout_min': 30})
        self.assertEqual((limits['min_mem_gib'], limits['timeout_min'], limits['min_disk_gib']), (18, 30, 10))

    def test_slots_and_memory_must_be_whole_numbers(self):
        for key in ('slots', 'memory_gib'):
            with self.subTest(key), self.assertRaises(run.UsageError):
                run.resolve_limits(self.args(), {key: 2.5})
        self.assertEqual(run.resolve_limits(self.args(slots=3), {'slots': 1})['slots'], 3)
        self.assertEqual(run.resolve_limits(self.args(), {'slots': 4})['slots'], 4)

    def test_slots_are_between_one_and_four_and_parallel_runs_are_opt_in(self):
        self.assertEqual((run.LIMIT_DEFAULTS['slots'], run.LIMIT_DEFAULTS['memory_gib'], run.LIMIT_DEFAULTS['min_mem_gib']), (1, DEFAULT_MEMORY_GIB, DEFAULT_MIN_MEM_GIB))
        for slots in range(1, host_run.MAX_SLOTS + 1):
            self.assertEqual(host_run.limit_problems(argparse.Namespace(**{**host_run.DEFAULTS, 'slots': slots})), [])

    def test_non_numbers_in_the_environment_file_are_refused(self):
        for bad in ('15', True, None, [15], float('nan')):
            with self.subTest(bad), self.assertRaises(run.UsageError):
                run.resolve_limits(self.args(), {'min_mem_gib': bad} if bad is not None else {'min_mem_gib': {}})

    def test_environment_file_host_ci_must_be_an_object(self):
        with tempfile.NamedTemporaryFile('w', suffix='.json') as handle:
            json.dump({'environments': {'dev-test': {'ssh': 'root@host.example', 'root': '/srv/p', 'host_ci': 'x'}}}, handle)
            handle.flush()
            with mock.patch.object(run.local_environments, 'environments_file', return_value=Path(handle.name)), \
                    self.assertRaises(run.UsageError):
                run.load_environment('dev-test')

    def test_the_host_refuses_limits_that_weaken_the_gate(self):
        def problems(**given):
            values = {**host_run.DEFAULTS, **given}
            return host_run.limit_problems(argparse.Namespace(**values))
        self.assertEqual(problems(), [])
        self.assertEqual(problems(min_mem_gib=13, memory_gib=12), [])
        self.assertEqual(problems(min_mem_floor_gib=DEFAULT_MIN_MEM_GIB), [])  # up to min-mem-gib is allowed
        for given in ({'min_mem_gib': 8}, {'min_mem_gib': 0}, {'min_disk_gib': 0}, {'timeout_min': 0},
                      {'timeout_min': 24 * 60 + 1}, {'cpus': 0}, {'memory_gib': 0}, {'build_timeout_min': 0},
                      {'slots': 0}, {'slots': host_run.MAX_SLOTS + 1}, {'slots': -1},
                      {'min_mem_floor_gib': 0}, {'min_mem_floor_gib': DEFAULT_MIN_MEM_GIB + 0.5}):
            with self.subTest(given):
                self.assertTrue(problems(**given))


def preflight_args(**given):
    return argparse.Namespace(**{**host_run.DEFAULTS, 'run_id': 'r0', 'slot': 0, **given})


def fake_meminfo(available_gib, swap_total_gib=8, swap_free_gib=0.2):
    gib = host_run.GIB
    return {'MemAvailable': int(available_gib * gib), 'SwapTotal': int(swap_total_gib * gib), 'SwapFree': int(swap_free_gib * gib)}


class Preflight(unittest.TestCase):
    def run_preflight(self, meminfo, ci_free_gib=100, docker_free_gib=100, **limits):
        frees = {'ci': ci_free_gib * host_run.GIB, 'docker': docker_free_gib * host_run.GIB}
        docker_info = subprocess.CompletedProcess([], 0, stdout='/var/lib/docker\n', stderr='')
        with mock.patch.object(host_run, 'meminfo', return_value=meminfo), mock.patch.object(host_run, 'say'), \
                mock.patch.object(host_run, 'docker', return_value=docker_info), \
                mock.patch.object(host_run, 'free_bytes', side_effect=lambda path: frees['docker' if 'docker' in str(path) else 'ci']):
            return host_run.preflight(Path('/ci'), preflight_args(**limits))

    def test_enough_memory_and_disk_passes(self):
        self.assertEqual(self.run_preflight(fake_meminfo(16.3))['problems'], [])

    def test_memory_just_under_the_threshold_blocks_and_just_over_passes(self):
        self.assertEqual(self.run_preflight(fake_meminfo(DEFAULT_MIN_MEM_GIB - 0.01))['problems'], ['available memory'])
        self.assertEqual(self.run_preflight(fake_meminfo(DEFAULT_MIN_MEM_GIB))['problems'], [])

    def test_memory_threshold_is_configurable(self):
        self.assertEqual(self.run_preflight(fake_meminfo(12.5), min_mem_gib=12.2)['problems'], [])
        facts = self.run_preflight(fake_meminfo(14), min_mem_gib=20)
        self.assertEqual(facts['problems'], ['available memory'])
        self.assertEqual(facts['required']['mem_available_bytes'], 20 * host_run.GIB)

    def run_with_others(self, available_gib, containers, usage, **limits):
        """Preflight against fake running host-ci containers: {id: (run id, memory limit GiB)} and {id: usage text}."""
        def fake_docker(*args, **kwargs):
            if args[0] == 'info':
                out = '/var/lib/docker\n'
            elif args[0] == 'ps':
                out = '\n'.join(containers) + '\n'
            elif args[0] == 'inspect':
                out = json.dumps([{'Id': short + 'f' * 52, 'Config': {'Labels': {'plinth.host-ci.run': run_id, 'plinth.host-ci.slot': '1'}},
                                   'HostConfig': {'Memory': int(limit * host_run.GIB)}} for short, (run_id, limit) in containers.items()])
            elif args[0] == 'stats':
                out = '\n'.join(f'{short} {text} / 8GiB' for short, text in usage.items()) + '\n'
            else:
                out = ''
            return subprocess.CompletedProcess(args, 0, stdout=out, stderr='')
        with mock.patch.object(host_run, 'meminfo', return_value=fake_meminfo(available_gib)), mock.patch.object(host_run, 'say'), \
                mock.patch.object(host_run, 'docker', fake_docker), mock.patch.object(host_run, 'free_bytes', return_value=100 * host_run.GIB):
            return host_run.preflight(Path('/ci'), preflight_args(**limits))

    def test_other_runs_remaining_headroom_is_added_to_the_threshold(self):
        containers = {'aaaaaaaaaaaa': ('other-run', 8)}
        usage = {'aaaaaaaaaaaa': '3GiB'}  # 5 GiB of its 8 GiB limit can still be claimed
        required = DEFAULT_MIN_MEM_GIB + 5
        facts = self.run_with_others(required - 0.1, containers, usage)
        self.assertEqual(facts['problems'], ['available memory'])
        self.assertEqual(facts['reserved_for_other_runs_bytes'], 5 * host_run.GIB)
        self.assertEqual(facts['required']['mem_available_bytes'], required * host_run.GIB)
        self.assertEqual([(item['container'], item['reserve_bytes']) for item in facts['other_runs']], [('aaaaaaaaaaaa', 5 * host_run.GIB)])
        self.assertEqual(self.run_with_others(required, containers, usage)['problems'], [])

    def test_a_container_over_its_limit_reserves_nothing_and_an_unreadable_one_reserves_all(self):
        facts = self.run_with_others(30, {'aaaaaaaaaaaa': ('r1', 8), 'bbbbbbbbbbbb': ('r2', 8)}, {'aaaaaaaaaaaa': '9GiB'})
        self.assertEqual(facts['reserved_for_other_runs_bytes'], 8 * host_run.GIB)

    def test_our_own_run_and_nothing_running_reserve_nothing(self):
        facts = self.run_with_others(DEFAULT_MIN_MEM_GIB, {'aaaaaaaaaaaa': ('r0', 8)}, {'aaaaaaaaaaaa': '1GiB'})
        self.assertEqual((facts['reserved_for_other_runs_bytes'], facts['problems']), (0, []))
        self.assertEqual(self.run_preflight(fake_meminfo(DEFAULT_MIN_MEM_GIB))['reserved_for_other_runs_bytes'], 0)

    def test_each_disk_is_checked_against_its_own_threshold(self):
        self.assertEqual(self.run_preflight(fake_meminfo(20), ci_free_gib=9)['problems'], ['ci disk free bytes'])
        self.assertEqual(self.run_preflight(fake_meminfo(20), docker_free_gib=9)['problems'], ['docker disk free bytes'])
        self.assertEqual(self.run_preflight(fake_meminfo(20), ci_free_gib=9, min_disk_gib=5)['problems'], [])

    def test_nearly_full_swap_is_a_warning_not_a_failure(self):
        facts = self.run_preflight(fake_meminfo(16.3, swap_total_gib=8, swap_free_gib=0.2))
        self.assertEqual((facts['problems'], facts['warnings']), ([], ['swap nearly full']))
        self.assertEqual(self.run_preflight(fake_meminfo(16.3, swap_free_gib=6))['warnings'], [])
        self.assertEqual(self.run_preflight(fake_meminfo(16.3, swap_total_gib=0, swap_free_gib=0))['warnings'], [])


class FakeDocker:
    """Records docker calls; `inspect` returns the configured container state."""

    def __init__(self, state, stopped=None, container_id='c' * 64):
        self.calls = []
        self.state = state
        self.stopped = stopped
        self.container_id = container_id

    def __call__(self, *args, check=True, timeout=120, stdin=None):
        self.calls.append(args)
        if args[0] == 'inspect':
            return subprocess.CompletedProcess(args, 0, stdout=json.dumps([{'State': self.state, 'Id': self.container_id}]), stderr='')
        if args[0] in ('stop', 'kill') and self.stopped is not None:
            self.stopped.set()
        return subprocess.CompletedProcess(args, 0, stdout='', stderr='')


class FakeChild:
    """Stands in for `docker start --attach`; output ends at once, or when the container is stopped."""

    def __init__(self, wait_for=None):
        self.stdout = self
        self.wait_for = wait_for

    def read1(self, size):
        if self.wait_for is not None and not self.wait_for.wait(10):
            raise AssertionError('the container was never stopped')
        return b''

    def wait(self):
        return 0


class AttemptOutcomes(unittest.TestCase):
    """OOM and timeout regressions for #97's open item: run_attempt with stubbed Docker."""

    def attempt(self, state, entry_result=None, timeout_min=100, waits_for_stop=False, peak=None, host_available_gib=16, **limits):
        stopped = threading.Event() if waits_for_stop else None
        fake = FakeDocker(state, stopped)
        with tempfile.TemporaryDirectory() as base:
            root = Path(base)
            run_dir = root / 'run' / 'r1'
            run_dir.mkdir(parents=True)
            args = preflight_args(run_id='r1', sha='a' * 40, tree='b' * 40, timeout_min=timeout_min, **limits)
            ctx = {'args': args, 'root': root, 'run_dir': run_dir, 'containers': [], 'image': {'id': 'sha256:img'}}
            original_mkdir = Path.mkdir

            def mkdir_then_result(path, *a, **k):
                original_mkdir(path, *a, **k)
                if path.name == 'out' and entry_result is not None:
                    (path / 'result.json').write_text(json.dumps(entry_result))

            with mock.patch.object(host_run, 'docker', fake), \
                    mock.patch.object(host_run.os, 'chown'), \
                    mock.patch.object(host_run, 'configuration_problems', return_value=[]), \
                    mock.patch.object(host_run, 'read_memory_peak', return_value=peak), \
                    mock.patch.object(host_run, 'meminfo', return_value=fake_meminfo(host_available_gib)), \
                    mock.patch.object(Path, 'mkdir', mkdir_then_result), \
                    mock.patch.object(host_run.subprocess, 'Popen', return_value=FakeChild(stopped)), \
                    mock.patch.object(host_run, 'say'), mock.patch.object(host_run.sys, 'stdout', io.TextIOWrapper(io.BytesIO())):
                record, retry = host_run.run_attempt(1, ctx)
        return record, retry, fake

    PASSED = {'status': 'passed', 'cgroup': {'oom_kill': 0}, 'gates': [{'name': 'go vet', 'result': 'pass'}]}

    def test_a_clean_run_yields_no_failure_reasons(self):
        record, retry, _ = self.attempt({'ExitCode': 0, 'OOMKilled': False}, self.PASSED)
        self.assertEqual((record['status'], record['timed_out'], retry), ('passed', False, False))
        self.assertEqual(host_run.verdict(record), [])

    def test_a_container_killed_by_the_oom_killer_fails_and_is_not_retried(self):
        record, retry, _ = self.attempt({'ExitCode': 137, 'OOMKilled': True})
        self.assertTrue(record['oom_killed'])
        self.assertFalse(retry)
        reasons = host_run.verdict(record)
        self.assertIn('container OOMKilled', reasons)
        self.assertIn('container exit code 137', reasons)
        self.assertIn('entry status missing', reasons)

    def test_an_oom_inside_the_container_is_caught_from_the_cgroup_counter_even_with_exit_zero(self):
        entry = {**self.PASSED, 'cgroup': {'oom_kill': 2}}
        record, _, _ = self.attempt({'ExitCode': 0, 'OOMKilled': False}, entry)
        self.assertEqual(host_run.verdict(record), ['cgroup oom_kill counter is not zero'])

    def test_a_run_over_the_timeout_is_stopped_and_fails(self):
        record, retry, fake = self.attempt({'ExitCode': 143, 'OOMKilled': False}, timeout_min=0.0005, waits_for_stop=True)
        self.assertTrue(record['timed_out'])
        self.assertEqual(record['status'], 'timeout')
        self.assertFalse(retry)
        self.assertEqual([call for call in fake.calls if call[0] == 'stop'], [('stop', '--time', '20', 'plinth-ci-r1-a1')])
        self.assertIn('timeout', host_run.verdict(record))

    def test_no_timeout_stop_is_issued_when_the_run_ends_in_time(self):
        _, _, fake = self.attempt({'ExitCode': 0, 'OOMKilled': False}, self.PASSED)
        self.assertEqual([call for call in fake.calls if call[0] == 'stop'], [])

    def test_the_host_sampled_memory_peak_is_recorded_and_the_larger_of_host_and_entry_wins(self):
        record, _, _ = self.attempt({'ExitCode': 0, 'OOMKilled': False}, self.PASSED, peak=5 * host_run.GIB)
        self.assertEqual(record['memory_peak_bytes'], 5 * host_run.GIB)
        entry = {**self.PASSED, 'cgroup': {'oom_kill': 0, 'memory_peak_bytes': 6 * host_run.GIB}}
        record, _, _ = self.attempt({'ExitCode': 0, 'OOMKilled': False}, entry, peak=5 * host_run.GIB)
        self.assertEqual(record['memory_peak_bytes'], 6 * host_run.GIB)

    def test_an_unreadable_cgroup_leaves_the_peak_null(self):
        record, _, _ = self.attempt({'ExitCode': 0, 'OOMKilled': False}, self.PASSED, peak=None)
        self.assertIsNone(record['memory_peak_bytes'])

    def test_the_lowest_host_memory_seen_during_the_run_is_recorded(self):
        record, _, fake = self.attempt({'ExitCode': 0, 'OOMKilled': False}, self.PASSED, host_available_gib=7.5)
        self.assertEqual(record['mem_available_min_bytes'], int(7.5 * host_run.GIB))
        self.assertNotIn('host_memory_low', record)
        self.assertEqual([call for call in fake.calls if call[0] == 'kill'], [])

    def test_host_memory_under_the_floor_kills_only_our_container_and_ends_with_host_memory_low(self):
        record, retry, fake = self.attempt({'ExitCode': 137, 'OOMKilled': False}, waits_for_stop=True, host_available_gib=1.5)
        self.assertEqual([call for call in fake.calls if call[0] == 'kill'], [('kill', 'plinth-ci-r1-a1')])
        self.assertEqual(record['status'], 'host_memory_low')
        self.assertEqual(record['host_memory_low'], {'observed_mem_available_bytes': int(1.5 * host_run.GIB), 'floor_bytes': 2 * host_run.GIB,
                                                      'container_killed': True})
        self.assertEqual(record['mem_available_min_bytes'], int(1.5 * host_run.GIB))
        self.assertFalse(retry)
        self.assertTrue(any(reason.startswith('host memory low: MemAvailable 1.50 GiB') for reason in host_run.verdict(record)))

    def test_the_floor_is_configurable_and_exactly_at_the_floor_is_not_low(self):
        record, _, fake = self.attempt({'ExitCode': 0, 'OOMKilled': False}, self.PASSED, host_available_gib=3, min_mem_floor_gib=3)
        self.assertEqual((record['status'], [c for c in fake.calls if c[0] == 'kill']), ('passed', []))
        record, _, _ = self.attempt({'ExitCode': 137, 'OOMKilled': False}, waits_for_stop=True, host_available_gib=3, min_mem_floor_gib=3.5)
        self.assertEqual(record['status'], 'host_memory_low')

    def test_the_guard_retries_the_kill_until_it_succeeds_and_tolerates_unreadable_meminfo(self):
        stop = threading.Event()
        readings = iter([OSError('gone'), fake_meminfo(1), fake_meminfo(1)])
        kills = iter([1, 0])
        def fake_meminfo_call():
            value = next(readings)
            if isinstance(value, Exception):
                raise value
            return value
        def fake_docker(*args, **kwargs):
            return subprocess.CompletedProcess(args, next(kills), stdout='', stderr='')
        state = {'min': None}
        def wait(_):
            return state.get('killed') is True
        with mock.patch.object(host_run, 'meminfo', fake_meminfo_call), mock.patch.object(host_run, 'docker', fake_docker), mock.patch.object(host_run, 'say'), \
                mock.patch.object(stop, 'wait', wait):
            host_run.guard_host_memory(stop, 2 * host_run.GIB, 'c', state)
        self.assertEqual((state['killed'], state['min'], state['low']), (True, host_run.GIB, host_run.GIB))

    def test_container_is_created_with_the_slot_label(self):
        command = host_run.container_command('n', 'r1', 'sha256:img', Path('/b'), Path('/a'), preflight_args(slot=1), 'a' * 40, 'b' * 40)
        self.assertIn('plinth.host-ci.slot=1', command)
        self.assertEqual(command[command.index('--memory') + 1], f'{DEFAULT_MEMORY_GIB}g')

    def test_only_a_staging_identity_mismatch_is_retried(self):
        _, retry, _ = self.attempt({'ExitCode': 20, 'OOMKilled': False}, {'status': 'stage_mismatch'})
        self.assertTrue(retry)
        _, retry, _ = self.attempt({'ExitCode': 1, 'OOMKilled': False}, {'status': 'failed'})
        self.assertFalse(retry)


ACT_LOG = (
    "\x1b[36m[ci/frontend]\x1b[0m \U0001f3c1  Job succeeded\n"
    "[ci/go check] \U0001f3c1  Job failed\n"
    "[ci/go test race] \U0001f680  Start image=x\n")


class WorkflowReplay(unittest.TestCase):
    """The act mode (#86): output parsing, verdict, container limits, pinned download, commit status."""

    def report(self, results, exit_code=0, timed_out=False, events=('workflow_dispatch',)):
        jobs = [{'name': name, 'result': result} for name, result in results.items()]
        return {'events': [{'event': event, 'exit_code': exit_code, 'timed_out': timed_out, 'jobs': jobs} for event in events]}

    def test_job_results_are_read_from_act_output(self):
        self.assertEqual(host_run.parse_act_output(ACT_LOG), {'frontend': 'success', 'go check': 'failure'})

    def test_job_ids_and_names_come_from_the_act_list_table(self):
        table = ("Stage  Job ID        Job name       Workflow name  Workflow file  Events\n"
                 "0      frontend      frontend       ci             ci.yml         workflow_dispatch\n"
                 "0      go-check      go check       ci             ci.yml         workflow_dispatch\n"
                 "0      go-test-race  go test race   ci             ci.yml         workflow_dispatch\n")
        self.assertEqual(host_run.parse_job_list(table), [('frontend', 'frontend'), ('go-check', 'go check'), ('go-test-race', 'go test race')])
        # act prefixes its log lines with the job name (padded), not the id.
        results = host_run.parse_act_output("[ci/go test race    ] \U0001f3c1  Job succeeded\n")
        self.assertEqual(results.get('go test race'), 'success')

    def test_sizes_from_docker_stats(self):
        self.assertEqual(host_run.parse_size('1.5GiB'), int(1.5 * (1 << 30)))
        self.assertEqual(host_run.parse_size('512MiB'), 512 << 20)
        self.assertEqual(host_run.parse_size('garbage'), 0)

    def test_verdict_needs_every_event_and_every_job_to_succeed(self):
        ok = {'frontend': 'success', 'go check': 'success'}
        self.assertEqual(host_run.workflows_verdict(self.report(ok)), [])
        self.assertIn('workflow_dispatch/go check: failure', host_run.workflows_verdict(self.report({**ok, 'go check': 'failure'})))
        self.assertIn('workflow_dispatch/frontend: not_run', host_run.workflows_verdict(self.report({**ok, 'frontend': 'not_run'})))
        self.assertIn('workflow_dispatch: act exit code 1', host_run.workflows_verdict(self.report(ok, exit_code=1)))
        self.assertIn('workflow_dispatch: timeout', host_run.workflows_verdict(self.report(ok, timed_out=True)))
        with mock.patch.object(host_run, 'EVENTS', ('workflow_dispatch', 'push')):
            self.assertIn('not every event was replayed', host_run.workflows_verdict(self.report(ok, events=('workflow_dispatch',))))
        self.assertIn('no events were replayed', host_run.workflows_verdict({'events': []}))

    def test_act_containers_get_the_same_limits_as_the_gate_container(self):
        args = preflight_args(act_cache=Path('/ci/act-cache'), runner_image='img@sha256:' + '0' * 64, runner_name='plinth-ci-act:abc', act_job='', run_id='r1')
        command = host_run.act_command(Path('/ci/tools/act'), Path('/ci/run/r1/src'), 'workflow_dispatch', Path('/ci/run/r1/e.json'), args)
        options = command[command.index('--container-options') + 1]
        for fragment in ('--cpus 4', f'--memory {DEFAULT_MEMORY_GIB}g', f'--memory-swap {DEFAULT_MEMORY_GIB}g', 'no-new-privileges', host_run.LABEL, '--label plinth.host-ci.slot=0'):
            self.assertIn(fragment, options)
        self.assertIn('ubuntu-latest=plinth-ci-act:abc', command)  # kept for replaying older commits that routed to it
        self.assertIn('azure-f16=plinth-ci-act:abc', command)  # the self-built runner label every job of ci.yml uses (#685, #957)
        self.assertIn('plinth-azure=plinth-ci-act:abc', command)  # kept for replaying older commits with the Azure race route (#78)
        self.assertEqual(command[command.index('-W') + 1], '/ci/run/r1/src/.github/workflows/ci.yml')  # only ci.yml is replayed
        self.assertIn('--pull=false', command)  # the derived image exists only locally; act must not try to pull it
        self.assertEqual(command[command.index('--concurrent-jobs') + 1], '1')
        self.assertEqual(command[command.index('--container-daemon-socket') + 1], '-')
        self.assertNotIn('-j', command)
        self.assertEqual(host_run.act_command(Path('a'), Path('s'), 'workflow_dispatch', Path('e'), argparse.Namespace(**{**vars(args), 'act_job': 'frontend'}))[-2:], ['-j', 'frontend'])

    def test_every_runner_label_the_workflow_routes_to_is_mapped_to_the_runner_image(self):
        # act picks the first label of runs-on that has a -P mapping; generic self-hosted labels are not mapped.
        # Since #957 the default is the self-built runner (azure-f16); ubuntu-latest is the explicit last-fallback input.
        workflow = (HERE.parent.parent / '.github' / 'workflows' / 'ci.yml').read_text()
        routes = re.findall(r'^ {4}runs-on: (.+)$', workflow, re.M)
        self.assertEqual(len(routes), 3)
        self.assertEqual(len(set(routes)), 1)  # the same expression in all three jobs
        labels = set()
        for route in routes:
            labels.update(label for listed in re.findall(r"fromJSON\('(\[[^']*\])'\)", route) for label in json.loads(listed))
            labels.update(re.findall(r"&& '([\w.-]+)'", route))
        specific = labels - {'self-hosted', 'Linux', 'X64'}
        self.assertEqual(specific, {'azure-f16', 'ubuntu-latest'})
        args = preflight_args(act_cache=Path('/c'), runner_image='i', runner_name='plinth-ci-act:abc', act_job='', run_id='r1')
        command = host_run.act_command(Path('act'), Path('src'), 'workflow_dispatch', Path('e.json'), args)
        mapped = {command[i + 1].split('=')[0] for i, part in enumerate(command) if part == '-P'}
        self.assertLessEqual(specific, mapped)
        self.assertEqual({command[i + 1].split('=')[1] for i, part in enumerate(command) if part == '-P'}, {'plinth-ci-act:abc'})

    def test_the_replayed_event_is_the_manual_dispatch_ci_yml_declares_and_it_takes_the_self_built_runner(self):
        # ci.yml only has workflow_dispatch (#876), so it is the one event replayed (#900); every job runs on the
        # self-built runner label by default (#957), which is mapped to the limited runner image.
        self.assertEqual(host_run.EVENTS, ('workflow_dispatch',))
        payload = host_run.event_payload('workflow_dispatch', 'owner/repo')
        self.assertEqual((payload['ref'], payload['inputs'], payload['repository']['full_name']), ('refs/heads/main', {}, 'owner/repo'))
        self.assertNotIn('pull_request', payload)
        with self.assertRaises(ValueError):
            host_run.event_payload('pull_request', 'owner/repo')
        workflow = (HERE.parent.parent / '.github' / 'workflows' / 'ci.yml').read_text()
        self.assertRegex(workflow, r'(?m)^on:\n(?:  #.*\n)*  workflow_dispatch:\n')
        self.assertNotRegex(workflow, r'(?m)^  (pull_request|push):')

    def test_a_download_that_does_not_match_the_pinned_digest_is_refused_and_removed(self):
        with tempfile.TemporaryDirectory() as base:
            buffer = io.BytesIO()
            with tarfile.open(fileobj=buffer, mode='w:gz') as archive:
                info = tarfile.TarInfo('act')
                info.size = 3
                archive.addfile(info, io.BytesIO(b'abc'))
            with mock.patch.object(host_run.urllib.request, 'urlopen', return_value=io.BytesIO(buffer.getvalue())), \
                    mock.patch.object(host_run, 'say'), self.assertRaises(host_run.Stop) as stop:
                host_run.ensure_act(Path(base), 'v0.2.89', '0' * 64)
            self.assertEqual(stop.exception.status, 'act_checksum_mismatch')
            self.assertFalse((Path(base) / 'tools' / 'act-v0.2.89' / 'act.tar.gz').exists())
            self.assertFalse((Path(base) / 'tools' / 'act-v0.2.89' / 'act').exists())

    def test_the_derived_runner_image_is_named_after_its_recipe_and_built_once(self):
        args = preflight_args(runner_image='img@sha256:' + '0' * 64)
        calls = []
        def fake_docker(*a, **k):
            calls.append(a)
            return subprocess.CompletedProcess(a, 1 if a[0] == 'image' else 0, stdout='', stderr='')
        with mock.patch.object(host_run, 'docker', fake_docker), mock.patch.object(host_run, 'say'), \
                mock.patch.object(host_run.subprocess, 'run', return_value=subprocess.CompletedProcess([], 0)) as build:
            name = host_run.ensure_runner_image(args)
        self.assertRegex(name, r'^plinth-ci-act:[0-9a-f]{12}$')
        self.assertIn(b'sqlite3', build.call_args.kwargs['input'])
        self.assertIn(b'FROM img@sha256:', build.call_args.kwargs['input'])
        other = host_run.RUNNER_DOCKERFILE.format(base='other@sha256:' + '1' * 64)
        self.assertNotEqual(name.split(':')[1], __import__('hashlib').sha256(other.encode()).hexdigest()[:12])

    def test_an_interrupted_replay_stops_act_and_removes_its_job_containers(self):
        # A signal (client gone) raises Stop while the log is being read; act and its job container must
        # not outlive the run, since the slot lock is released when host_run.py exits.
        with tempfile.TemporaryDirectory() as base:
            root = Path(base)
            (root / 'results' / 'r1').mkdir(parents=True)
            run_dir = root / 'run' / 'r1'
            run_dir.mkdir(parents=True)
            args = preflight_args(run_id='r1', act_version='v0.2.89', act_sha256='0' * 64, runner_image='img@sha256:' + '0' * 64,
                                  repo_slug='o/r', act_job='', act_cache=root / 'act-cache', sha='a' * 40, tree='b' * 40)
            child = mock.Mock()
            child.poll.return_value = None
            child.stdout.read1.side_effect = host_run.Stop('interrupted', 130)
            removed = []
            def fake_docker(*a, **k):
                if a[:2] == ('rm', '-f'):
                    removed.append(a[2])
                return subprocess.CompletedProcess(a, 0, stdout='', stderr='')
            with mock.patch.object(host_run, 'ensure_act', return_value=Path('/act')), \
                    mock.patch.object(host_run, 'ensure_runner_image', return_value='plinth-ci-act:abc'), \
                    mock.patch.object(host_run, 'checkout_source', return_value=run_dir / 'src'), \
                    mock.patch.object(host_run, 'act_list_jobs', return_value=[('frontend', 'frontend')]), \
                    mock.patch.object(host_run, 'maintenance_lock', return_value=contextlib.nullcontext()), \
                    mock.patch.object(host_run, 'peak_container_memory', return_value=0), \
                    mock.patch.object(host_run, 'slot_containers', return_value=['act-job-1']), \
                    mock.patch.object(host_run, 'docker', fake_docker), mock.patch.object(host_run, 'say'), \
                    mock.patch.object(host_run.subprocess, 'run', return_value=subprocess.CompletedProcess([], 0, stdout='act version 0.2.89')), \
                    mock.patch.object(host_run.subprocess, 'Popen', return_value=child), \
                    self.assertRaises(host_run.Stop):
                host_run.run_workflows({'args': args, 'root': root, 'run_dir': run_dir, 'containers': []})
        child.kill.assert_called_once()
        self.assertIn('act-job-1', removed)

    def test_act_job_is_checked_before_anything_is_uploaded(self):
        # A leading dash would reach host_run.py's parser (or act) as an option, e.g. --help.
        for argv in (['--act-job', 'frontend'], ['--workflows', '--act-job', 'go test; true'], ['--workflows', '--act-job=--help'],
                     ['--workflows', '--act-job=-x']):
            with self.subTest(argv), mock.patch('sys.stderr', new=io.StringIO()), self.assertRaises(SystemExit) as stop, \
                    mock.patch.object(run, 'upload') as upload, \
                    mock.patch.object(run, 'load_environment', side_effect=AssertionError('reached the host')):
                run.main(argv)
            self.assertEqual(stop.exception.code, 2)
            upload.assert_not_called()
        self.assertTrue(host_run.ACT_JOB.fullmatch('go-test-race'))
        for job in ('--help', '-x', 'go test', 'é'):
            self.assertIsNone(host_run.ACT_JOB.fullmatch(job), job)

    def test_a_timed_out_act_that_ignores_sigterm_is_killed(self):
        # act may hang while stopping its containers; the slot must not stay held past the timeout.
        with tempfile.TemporaryDirectory() as base:
            root = Path(base)
            (root / 'results' / 'r1').mkdir(parents=True)
            run_dir = root / 'run' / 'r1'
            run_dir.mkdir(parents=True)
            args = preflight_args(run_id='r1', act_version='v0.2.89', act_sha256='0' * 64, runner_image='img@sha256:' + '0' * 64,
                                  repo_slug='o/r', act_job='', act_cache=root / 'act-cache', sha='a' * 40, tree='b' * 40, timeout_min=0)
            killed = threading.Event()
            child = mock.Mock()
            child.returncode = -9
            child.poll.return_value = -9
            def wait(timeout=None):
                # SIGTERM is ignored: only the kill ends act.
                if timeout is not None and not killed.is_set():
                    raise subprocess.TimeoutExpired('act', timeout)
                killed.wait(5)
            child.wait.side_effect = wait
            child.kill.side_effect = killed.set
            child.stdout.read1.side_effect = lambda size: (killed.wait(5), b'')[1]
            fake_docker = lambda *a, **k: subprocess.CompletedProcess(a, 0, stdout='', stderr='')
            with mock.patch.object(host_run, 'ensure_act', return_value=Path('/act')), \
                    mock.patch.object(host_run, 'ensure_runner_image', return_value='plinth-ci-act:abc'), \
                    mock.patch.object(host_run, 'checkout_source', return_value=run_dir / 'src'), \
                    mock.patch.object(host_run, 'act_list_jobs', return_value=[('frontend', 'frontend')]), \
                    mock.patch.object(host_run, 'maintenance_lock', return_value=contextlib.nullcontext()), \
                    mock.patch.object(host_run, 'peak_container_memory', return_value=0), \
                    mock.patch.object(host_run, 'slot_containers', return_value=[]), \
                    mock.patch.object(host_run, 'ACT_STOP_GRACE_SECONDS', 0.01), \
                    mock.patch.object(host_run, 'docker', fake_docker), mock.patch.object(host_run, 'say'), \
                    mock.patch.object(host_run.subprocess, 'run', return_value=subprocess.CompletedProcess([], 0, stdout='act version 0.2.89')), \
                    mock.patch.object(host_run.subprocess, 'Popen', return_value=child):
                report = host_run.run_workflows({'args': args, 'root': root, 'run_dir': run_dir, 'containers': []})
        child.terminate.assert_called_once()
        child.kill.assert_called_once()
        self.assertTrue(report['events'][0]['timed_out'])

    def test_jobs_are_listed_from_the_one_workflow_file_that_is_replayed(self):
        # A job of another workflow file would be expected but never run (not_run), failing every replay.
        with mock.patch.object(host_run.subprocess, 'run', return_value=subprocess.CompletedProcess([], 0, stdout='', stderr='')) as listed:
            host_run.act_list_jobs(Path('/act'), Path('/ci/run/r1/src'), 'workflow_dispatch')
        command = listed.call_args.args[0]
        self.assertEqual(command[command.index('-W') + 1], '/ci/run/r1/src/.github/workflows/ci.yml')

    def test_pins_are_well_formed(self):
        self.assertRegex(run.ACT_VERSION, host_run.ACT_VERSION.pattern)
        self.assertRegex(run.ACT_SHA256, r'^[0-9a-f]{64}$')
        self.assertRegex(run.RUNNER_IMAGE, host_run.RUNNER_IMAGE.pattern)

    def test_commit_status_reflects_the_verdict_and_counts(self):
        passing = {'mode': 'workflows', 'verdict': 'pass', 'workflows': {'act_pinned': 'v0.2.89', **self.report({'a': 'success', 'b': 'success'})}}
        self.assertEqual(run.status_of(passing), ('success', '2/2 workflow jobs passed in 1 events, act v0.2.89'))
        failing = {'mode': 'workflows', 'verdict': 'fail', 'reasons': ['workflow_dispatch/a: failure'],
                   'workflows': {'act_pinned': 'v0.2.89', 'filter_job': 'a', **self.report({'a': 'failure'})}}
        state, text = run.status_of(failing)
        self.assertEqual(state, 'failure')
        self.assertIn('0/1 workflow jobs passed', text)
        self.assertIn('only job a', text)
        gates = [{'name': 'go vet', 'result': 'pass'}, {'name': 'go test race', 'result': 'fail'}, {'name': 'external links', 'result': 'not_run'}]
        self.assertEqual(run.status_of({'verdict': 'fail', 'attempts': [{'entry': {'gates': gates}}], 'reasons': ['gate go test race: fail']}),
                         ('failure', '1/2 gates passed (verify-local --race, clean container); gate go test race: fail'))
        self.assertIsNone(run.status_of({'verdict': 'not_run'}))

    def test_status_is_written_with_gh_under_the_right_context_and_never_for_not_run(self):
        patcher = mock.patch('builtins.print')
        patcher.start()
        self.addCleanup(patcher.stop)
        calls = []
        def fake_run(command, **kwargs):
            calls.append(command)
            return subprocess.CompletedProcess(command, 0, stdout='', stderr='')
        result = {'mode': 'workflows', 'verdict': 'pass', 'workflows': {'act_pinned': 'v1.2.3', **self.report({'a': 'success'})}}
        with mock.patch.object(run, 'repo_slug', return_value='o/r'), mock.patch.object(run.subprocess, 'run', fake_run):
            self.assertTrue(run.write_status(Path('.'), 'f' * 40, result))
            self.assertFalse(run.write_status(Path('.'), 'f' * 40, {'verdict': 'not_run'}))
        self.assertEqual(len(calls), 1)
        self.assertEqual(calls[0][:5], ['gh', 'api', '-X', 'POST', f"repos/o/r/statuses/{'f' * 40}"])
        self.assertIn('context=host-ci/workflows', calls[0])
        self.assertIn('state=success', calls[0])
        self.assertFalse(any(part.startswith('target_url') for part in calls[0]))
        with mock.patch.object(run, 'repo_slug', return_value='o/r'), mock.patch.object(run.subprocess, 'run', fake_run):
            run.write_status(Path('.'), 'f' * 40, {'verdict': 'fail', 'attempts': [{'entry': {'gates': []}}]})
        self.assertIn('context=host-ci/gates', calls[-1])
        self.assertIn('state=failure', calls[-1])


REAL_RUN = subprocess.run
GIT_ENV = {'GIT_CONFIG_GLOBAL': os.devnull, 'GIT_CONFIG_NOSYSTEM': '1', 'GIT_AUTHOR_NAME': 't', 'GIT_AUTHOR_EMAIL': 't@example.invalid',
           'GIT_COMMITTER_NAME': 't', 'GIT_COMMITTER_EMAIL': 't@example.invalid'}


class DocsFastPath(unittest.TestCase):
    """Docs-only commits (#714, #737): local snapshot scan, git diff --check and the tests reading a changed doc on a
    temporary checkout, same host-ci/gates status, else full gates."""

    # Test files of the temporary repository: each names one doc, as the real tests do.
    TESTS = {
        'scripts/tests/test_readme.py': "Path('README.md').read_text()\n",
        'internal/x/x_test.go': 'os.ReadFile("../../docs/read.md")\n',
        'src/__tests__/ui.test.ts': "readFileSync('docs/ui.md')\n",
        'scripts/tests/fixtures/odd.txt': 'docs/odd.md\n',  # names a doc but is no runnable test
        'scripts/tests/test_docs_claims.py': 'pass\n',  # the fixed test (#893): this fixture names no doc
    }
    CLAIMS = [run.sys.executable, '-m', 'unittest', 'discover', '-s', 'scripts/tests', '-p', 'test_docs_claims.py']

    def setUp(self):
        patcher = mock.patch.dict(os.environ, GIT_ENV)
        patcher.start()
        self.addCleanup(patcher.stop)
        base = tempfile.TemporaryDirectory()
        self.addCleanup(base.cleanup)
        self.repo = Path(base.name) / 'repo'
        self.out = Path(base.name) / 'out'
        self.repo.mkdir()
        self.git('init', '-q')
        self.git('remote', 'add', 'origin', 'https://github.com/o/r.git')
        self.base = self.commit({'README.md': 'Plinth\n', 'main.go': 'package main\n', 'docs/fake-register.md': '# register\n',
                                 'docs/read.md': 'read\n', 'docs/ui.md': 'ui\n', 'docs/odd.md': 'odd\n', **self.TESTS})
        self.git('update-ref', run.DOCS_BASE_REF, self.base)

    def git(self, *args):
        return REAL_RUN(['git', '-C', str(self.repo), *args], check=True, capture_output=True, text=True).stdout.strip()

    def commit(self, files, parent=None):
        """Commit on top of parent (default HEAD); a None content deletes the file."""
        if parent:
            self.git('checkout', '-q', '--detach', parent)
        for path, content in files.items():
            target = self.repo / path
            if content is None:
                self.git('rm', '-q', path)
                continue
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(content)
            self.git('add', path)
        self.git('commit', '-q', '-m', 'change')
        return self.git('rev-parse', 'HEAD')

    def main(self, sha, *extra, snapshot_code=0, test_codes=None, missing_tools=(), install_code=0):
        """run.main against the temp repo: git is real, the snapshot scan, the test runners, pnpm install and gh are
        stubbed, the host is never reached. test_codes maps a test target to its exit code (default 0)."""
        calls = {'snapshot': [], 'gh': [], 'tests': [], 'install': []}
        self.scratches = []

        def fake_run(command, **kwargs):
            if command[0] == 'git':
                return REAL_RUN(command, **kwargs)
            if command[0] == 'gh':
                calls['gh'].append(command)
                return subprocess.CompletedProcess(command, 0, stdout='', stderr='')
            if str(command[1]).endswith('make-public-snapshot.py'):
                calls['snapshot'].append(command)
                return subprocess.CompletedProcess(command, snapshot_code, stdout='', stderr='' if snapshot_code == 0 else '[snapshot] 1 forbidden match(es)')
            if command[:2] == ['pnpm', 'install']:
                calls['install'].append((command, kwargs['cwd']))
                return subprocess.CompletedProcess(command, install_code, stdout='', stderr='lockfile out of date' if install_code else '')
            if command[0] in ('go', 'pnpm') or command[1:3] == ['-m', 'unittest']:
                self.assertTrue(Path(kwargs['cwd'], '.git').is_file(), 'tests run in the temporary checkout')
                self.assertEqual(REAL_RUN(['git', '-C', kwargs['cwd'], 'rev-parse', 'HEAD'], capture_output=True, text=True).stdout.strip(), sha)
                target = command[-1] if command[0] != run.sys.executable else f'{command[-3]}/{command[-1]}'
                calls['tests'].append(command)
                code = (test_codes or {}).get(target, 0)
                return subprocess.CompletedProcess(command, code, stdout='', stderr='FAIL: TestReadsDoc' if code else '')
            raise AssertionError(f'unexpected command {command}')

        real_mkdtemp = tempfile.mkdtemp

        def mkdtemp(**kwargs):
            self.scratches.append(Path(real_mkdtemp(**kwargs)))
            return str(self.scratches[-1])

        full = mock.Mock(side_effect=run.UsageError('full gates reached'))
        which = mock.Mock(side_effect=lambda tool: None if tool in missing_tools else f'/usr/local/bin/{tool}')
        with mock.patch.object(run.subprocess, 'run', fake_run), mock.patch.object(run, 'toolchain_inputs', return_value=[]), \
                mock.patch.object(run, 'load_environment', full), mock.patch.object(run.shutil, 'which', which), \
                mock.patch.object(run.tempfile, 'mkdtemp', mkdtemp), mock.patch.object(run, 'gates_status', return_value=None), \
                mock.patch.object(run.sys, 'stdout', io.StringIO()), mock.patch.object(run.sys, 'stderr', io.StringIO()):
            code = run.main([sha, '--repo', str(self.repo), '--out', str(self.out), *extra])
        return code, calls, full.called

    def assert_checkout_removed(self):
        for scratch in self.scratches:
            self.assertFalse(scratch.exists(), f'{scratch} is left behind')
        listed = self.git('worktree', 'list', '--porcelain')
        self.assertEqual(listed.count('worktree '), 1, listed)

    def status_fields(self, command):
        return dict(part.split('=', 1) for part in command if '=' in part and not part.startswith('repos/'))

    def results(self):
        (run_dir,) = self.out.iterdir()
        return json.loads((run_dir / 'result.json').read_text())

    def results_of(self, sha):
        (run_dir,) = [path for path in self.out.iterdir() if f'-{sha[:12]}-' in path.name]
        return json.loads((run_dir / 'result.json').read_text())

    def test_only_a_non_empty_set_of_markdown_files_other_than_the_fake_register_is_docs_only(self):
        self.assertTrue(run.is_docs_only(['guide.md', 'docs/a.md', 'notes/howto.md']))
        self.assertTrue(run.is_docs_only(['README.md', 'AGENTS.md', 'dev_test.md']))  # read by tests: their tests run (#737)
        self.assertEqual(run.DOCS_FAST_PATH_EXCLUDED, ('docs/fake-register.md',))
        for excluded in run.DOCS_FAST_PATH_EXCLUDED:
            with self.subTest(excluded):
                self.assertFalse(run.is_docs_only([excluded]))
                self.assertFalse(run.is_docs_only(['docs/a.md', excluded]))
        for paths in ([], ['guide.md', 'main.go'], ['docs/fake-register.md'], ['docs/fake-register.md', 'README.md'],
                      ['notes.md.bak'], ['docs/a.md', '.github/workflows/ci.yml'], ['docs/image.png'], ['docs/A.MD']):
            with self.subTest(paths):
                self.assertFalse(run.is_docs_only(paths))

    def test_the_change_set_is_taken_from_the_merge_base_with_origin_main(self):
        self.commit({'docs/a.md': 'a\n'})
        main_ahead = self.commit({'main.go': 'package main // newer\n'}, parent=self.base)
        self.git('update-ref', run.DOCS_BASE_REF, main_ahead)  # main moved on with code: not part of the change
        docs = self.commit({'docs/b.md': 'b\n'}, parent=self.base)
        self.assertEqual(run.docs_change_set(self.repo, docs), (self.base, ['docs/b.md']))

    def test_renames_and_deletions_of_code_are_not_docs_only(self):
        self.git('mv', 'main.go', 'main.md')
        self.git('commit', '-q', '-m', 'rename')
        base, paths = run.docs_change_set(self.repo, self.git('rev-parse', 'HEAD'))
        self.assertEqual(sorted(paths), ['main.go', 'main.md'])
        self.assertFalse(run.is_docs_only(paths))
        deleted = self.commit({'main.go': None, 'docs/a.md': 'a\n'}, parent=self.base)
        self.assertFalse(run.is_docs_only(run.docs_change_set(self.repo, deleted)[1]))

    def test_a_missing_origin_main_or_merge_base_tells_nothing(self):
        docs = self.commit({'docs/a.md': 'a\n'})
        self.git('checkout', '-q', '--orphan', 'unrelated')
        self.git('rm', '-rq', '--cached', '.')
        orphan = self.commit({'other.md': 'x\n'})
        self.assertEqual(run.docs_change_set(self.repo, orphan), (None, None))
        self.git('update-ref', '-d', run.DOCS_BASE_REF)
        self.git('branch', 'origin/main', self.base)  # a local branch of that name must not stand in for the remote ref
        self.assertEqual(run.docs_change_set(self.repo, docs), (None, None))

    def test_a_docs_only_commit_passes_without_the_environment_file_and_writes_the_gates_status(self):
        docs = self.commit({'docs/a.md': 'a\n', 'guide.md': 'Plinth docs\n'})
        code, calls, full = self.main(docs, '--target-url', 'https://example.invalid/issue')
        self.assertEqual((code, full), (0, False))
        self.assertEqual(calls['snapshot'][0][-3:], ['check', '--rev', docs])
        (status,) = calls['gh']
        self.assertEqual(status[4], f'repos/o/r/statuses/{docs}')
        fields = self.status_fields(status)
        self.assertEqual((fields['context'], fields['state'], fields['target_url']), ('host-ci/gates', 'success', 'https://example.invalid/issue'))
        self.assertIn('纯文档轻量通道', fields['description'])
        self.assertIn('未跑完整门禁', fields['description'])
        result = self.results()
        self.assertEqual((result['mode'], result['verdict'], result['sha']), ('docs', 'pass', docs))
        self.assertEqual(result['docs_fast_path']['base'], self.base)
        self.assertEqual(sorted(result['docs_fast_path']['files']), ['docs/a.md', 'guide.md'])
        self.assertEqual([check['result'] for check in result['docs_fast_path']['checks']], ['pass', 'pass', 'pass'])
        # No test reads these docs, but the fixed test_docs_claims always runs (#893).
        self.assertEqual((result['docs_fast_path']['tests'], result['docs_fast_path']['targets'], calls['tests']),
                         ({}, ['scripts/tests/test_docs_claims.py'], [self.CLAIMS]))
        self.assertTrue(fields['description'].startswith(run.DOCS_FAST_PATH_TESTS_LABEL + ':'))
        self.assert_checkout_removed()

    def test_a_doc_read_by_tests_runs_those_tests_on_the_checkout_and_says_so(self):
        docs = self.commit({'README.md': 'Plinth changed\n', 'docs/read.md': 'read changed\n', 'docs/ui.md': 'ui changed\n', 'docs/a.md': 'a\n'})
        code, calls, full = self.main(docs)
        self.assertEqual((code, full), (0, False))
        self.assertEqual(calls['tests'], [
            ['go', 'test', '-count=1', './internal/x'],
            self.CLAIMS,
            [run.sys.executable, '-m', 'unittest', 'discover', '-s', 'scripts/tests', '-p', 'test_readme.py'],
            ['pnpm', 'exec', 'vitest', 'run', 'src/__tests__/ui.test.ts']])
        (install,) = calls['install']
        self.assertEqual(install[0], ['pnpm', 'install', '--frozen-lockfile'])
        report = self.results()['docs_fast_path']
        self.assertEqual(report['tests'], {'README.md': ['scripts/tests/test_readme.py'], 'docs/read.md': ['internal/x/x_test.go'],
                                           'docs/ui.md': ['src/__tests__/ui.test.ts']})
        self.assertEqual([check['name'] for check in report['checks']], [
            'public snapshot', 'git diff --check', 'test ./internal/x', 'test scripts/tests/test_docs_claims.py',
            'test scripts/tests/test_readme.py', 'test src/__tests__/ui.test.ts'])
        fields = self.status_fields(calls['gh'][0])
        self.assertEqual((fields['context'], fields['state']), ('host-ci/gates', 'success'))
        self.assertTrue(fields['description'].startswith('纯文档轻量通道（含相关测试），未跑完整门禁: 6/6 checks passed'))
        self.assert_checkout_removed()

    def test_only_the_tests_of_the_changed_doc_run_and_a_deleted_doc_still_maps_to_its_tests(self):
        readme = self.commit({'README.md': 'Plinth changed\n'})
        code, calls, _ = self.main(readme)
        self.assertEqual((code, [command[-1] for command in calls['tests']], calls['install']), (0, ['test_docs_claims.py', 'test_readme.py'], []))
        deleted = self.commit({'docs/read.md': None}, parent=self.base)
        code, calls, _ = self.main(deleted)
        self.assertEqual((code, calls['tests']), (0, [['go', 'test', '-count=1', './internal/x'], self.CLAIMS]))
        self.assertEqual(self.results_of(deleted)['docs_fast_path']['tests'], {'docs/read.md': ['internal/x/x_test.go']})

    def test_a_failing_related_test_falls_back_to_the_full_gates_and_writes_no_status(self):
        # The test ran on this machine, not in the clean container: its failure cannot tell the commit from the
        # machine (the specgit CLI, the pnpm store), so no failure is posted; the full gates decide.
        docs = self.commit({'docs/read.md': 'read changed\n'})
        code, calls, full = self.main(docs, test_codes={'./internal/x': 1})
        self.assertEqual((code, full, calls['gh']), (2, True, []))
        self.assertEqual(calls['tests'], [['go', 'test', '-count=1', './internal/x'], self.CLAIMS])  # they did run here first
        self.assertFalse(self.out.exists())  # no fast-path result either
        self.assert_checkout_removed()

    def test_a_failing_deterministic_check_still_fails_even_when_a_related_test_also_fails(self):
        docs = self.commit({'docs/read.md': 'read changed\n'})
        code, calls, full = self.main(docs, snapshot_code=1, test_codes={'./internal/x': 1})
        self.assertEqual((code, full), (1, False))
        fields = self.status_fields(calls['gh'][0])
        self.assertEqual((fields['context'], fields['state']), ('host-ci/gates', 'failure'))
        self.assertIn('check public snapshot: fail', fields['description'])
        self.assertEqual(self.results()['verdict'], 'fail')
        self.assert_checkout_removed()

    def test_a_related_test_that_cannot_run_here_falls_back_to_the_full_gates(self):
        cases = {
            'go missing': ({'docs/read.md': 'x\n'}, {'missing_tools': ('go',)}),
            'pnpm missing': ({'docs/ui.md': 'x\n'}, {'missing_tools': ('pnpm',)}),
            'pnpm install fails': ({'docs/ui.md': 'x\n'}, {'install_code': 1}),
            'no runner for the file naming the doc': ({'docs/odd.md': 'x\n'}, {}),
        }
        for label, (files, options) in cases.items():
            with self.subTest(label):
                sha = self.commit(files, parent=self.base)
                code, calls, full = self.main(sha, **options)
                self.assertEqual((code, full, calls['snapshot'], calls['gh'], calls['tests']), (2, True, [], [], []))
                self.assertFalse(self.out.exists())
                self.assert_checkout_removed()

    def test_the_plan_falls_back_on_an_empty_or_failed_scan_or_a_test_missing_from_the_commit(self):
        with self.assertRaisesRegex(run.DocsFallback, 'found no doc'), mock.patch.object(run, 'markdown_read_by_tests', return_value={}):
            run.plan_docs_tests(self.repo, ['docs/a.md'])
        failed = mock.Mock(side_effect=subprocess.CalledProcessError(128, ['git', 'ls-files']))
        with self.assertRaisesRegex(run.DocsFallback, 'scan failed'), mock.patch.object(run, 'markdown_read_by_tests', failed):
            run.plan_docs_tests(self.repo, ['docs/a.md'])
        gone = {'docs/read.md': {'internal/gone/gone_test.go'}}
        with self.assertRaisesRegex(run.DocsFallback, 'not in the commit'), mock.patch.object(run, 'markdown_read_by_tests', return_value=gone):
            run.plan_docs_tests(self.repo, ['docs/read.md'])
        with mock.patch.object(run.shutil, 'which', return_value='/usr/local/bin/tool'):
            # No changed doc is read by a test: only the fixed test_docs_claims runs (#893).
            self.assertEqual(run.plan_docs_tests(self.repo, ['docs/a.md']), ({}, [('python', 'scripts/tests/test_docs_claims.py')]))
        with self.assertRaisesRegex(run.DocsFallback, 'scripts/tests/test_gone.py is not in the commit'), \
                mock.patch.object(run, 'DOCS_FIXED_TESTS', (('python', 'scripts/tests/test_gone.py'),)):
            run.plan_docs_tests(self.repo, ['docs/a.md'])

    def test_the_checkout_is_removed_even_when_a_check_raises(self):
        docs = self.commit({'docs/read.md': 'x\n'})
        with mock.patch.object(run, 'docs_check', side_effect=RuntimeError('boom')), self.assertRaises(RuntimeError):
            self.main(docs)
        self.assert_checkout_removed()

    def test_test_files_map_to_runners(self):
        self.assertEqual(run.docs_test_target('internal/app/a_test.go'), ('go', './internal/app'))
        self.assertEqual(run.docs_test_target('scripts/tests/test_a.py'), ('python', 'scripts/tests/test_a.py'))
        self.assertEqual(run.docs_test_target('src/x/y.test.tsx'), ('vitest', 'src/x/y.test.tsx'))
        for source in ('scripts/tests/helpers.py', 'scripts/tests/fixtures/a.json', 'src/__tests__/helpers/setup.ts'):
            self.assertIsNone(run.docs_test_target(source))

    def test_a_snapshot_finding_or_a_whitespace_error_fails_with_a_failure_status(self):
        docs = self.commit({'docs/a.md': 'a\n'})
        code, calls, full = self.main(docs, snapshot_code=1)
        self.assertEqual((code, full), (1, False))
        fields = self.status_fields(calls['gh'][0])
        self.assertEqual((fields['context'], fields['state']), ('host-ci/gates', 'failure'))
        self.assertTrue(fields['description'].startswith(run.DOCS_FAST_PATH_TESTS_LABEL))
        self.assertIn('check public snapshot: fail', fields['description'])
        self.assertEqual(self.results()['reasons'], ['check public snapshot: fail'])
        for path in self.out.iterdir():
            (path / 'result.json').unlink()
            path.rmdir()
        trailing = self.commit({'docs/b.md': 'trailing space   \n'})
        code, calls, _ = self.main(trailing)
        self.assertEqual(code, 1)
        self.assertEqual(self.status_fields(calls['gh'][0])['state'], 'failure')
        self.assertEqual(self.results()['reasons'], ['check git diff --check: fail'])

    def test_no_status_skips_the_status_but_keeps_the_verdict(self):
        docs = self.commit({'docs/a.md': 'a\n'})
        code, calls, _ = self.main(docs, '--no-status')
        self.assertEqual((code, calls['gh']), (0, []))

    def test_everything_else_falls_back_to_the_full_gates(self):
        docs = self.commit({'docs/a.md': 'a\n'})
        cases = {
            'docs and code': self.commit({'docs/b.md': 'b\n', 'main.go': 'package main // x\n'}, parent=self.base),
            'generated fake register': self.commit({'docs/fake-register.md': '# changed\n'}, parent=self.base),
            'generated fake register and a doc read by tests': self.commit({'docs/fake-register.md': '# changed\n', 'README.md': 'x\n'}, parent=self.base),
            'empty change set': self.base,
        }
        nothing = {'snapshot': [], 'gh': [], 'tests': [], 'install': []}
        for label, sha in cases.items():
            with self.subTest(label):
                code, calls, full = self.main(sha)
                self.assertEqual((code, full, calls), (2, True, nothing))
        for label, extra in (('--no-docs-fast-path', ['--no-docs-fast-path']), ('--workflows', ['--workflows'])):
            with self.subTest(label):
                code, calls, full = self.main(docs, *extra)
                self.assertEqual((code, full, calls), (2, True, nothing))
        self.git('update-ref', '-d', run.DOCS_BASE_REF)
        code, calls, full = self.main(docs)
        self.assertEqual((code, full, calls), (2, True, nothing))

    def test_the_status_text_leads_with_the_fast_path_label_and_fits(self):
        checks = [{'name': 'public snapshot', 'result': 'pass'}, {'name': 'git diff --check', 'result': 'fail'}]
        state, text = run.status_of({'mode': 'docs', 'verdict': 'fail', 'reasons': ['check git diff --check: fail' + ' x' * 200],
                                     'docs_fast_path': {'checks': checks}})
        self.assertEqual(state, 'failure')
        self.assertTrue(text.startswith('纯文档轻量通道，未跑完整门禁: 1/2 checks passed'))
        self.assertLessEqual(len(text), 140)
        self.assertEqual(run.STATUS_CONTEXTS['docs'], run.STATUS_CONTEXTS['gates'])


class OncePerTree(unittest.TestCase):
    """Once per tree (#957): an existing host-ci/gates success on the commit, or on a commit of origin/main with the same
    tree, ends run.py before anything starts; --force runs anyway; the written status carries tree=<12 hex digits>."""

    def setUp(self):
        patcher = mock.patch.dict(os.environ, GIT_ENV)
        patcher.start()
        self.addCleanup(patcher.stop)
        base = tempfile.TemporaryDirectory()
        self.addCleanup(base.cleanup)
        self.repo = Path(base.name) / 'repo'
        self.repo.mkdir()
        self.git('init', '-q')
        self.git('remote', 'add', 'origin', 'https://github.com/o/r.git')
        (self.repo / 'main.go').write_text('package main\n')
        self.git('add', 'main.go')
        self.git('commit', '-q', '-m', 'base')
        self.base = self.git('rev-parse', 'HEAD')
        # A PR head, then the merge commit that lands it: two SHAs, one tree (the shape of #843, #862 and #937).
        self.git('checkout', '-q', '-b', 'pr')
        (self.repo / 'main.go').write_text('package main // pr\n')
        self.git('commit', '-q', '-am', 'pr')
        self.head = self.git('rev-parse', 'HEAD')
        self.git('checkout', '-q', '--detach', self.base)
        self.git('merge', '-q', '--no-ff', '-m', 'merge', self.head)
        self.merge = self.git('rev-parse', 'HEAD')
        self.git('update-ref', run.DOCS_BASE_REF, self.merge)
        self.tree = self.git('rev-parse', f'{self.merge}^{{tree}}')

    def git(self, *args):
        return REAL_RUN(['git', '-C', str(self.repo), *args], check=True, capture_output=True, text=True).stdout.strip()

    def main(self, sha, statuses, *extra):
        """(exit code, stdout, shas whose status was read, whether the full run was reached)."""
        read = []

        def gates_status(slug, commit, repo):
            read.append(commit)
            return statuses.get(commit)

        full = mock.Mock(side_effect=run.UsageError('full gates reached'))
        out = io.StringIO()
        with mock.patch.object(run, 'gates_status', gates_status), mock.patch.object(run, 'load_environment', full), \
                mock.patch.object(run, 'toolchain_inputs', return_value=[]), \
                mock.patch.object(run.sys, 'stdout', out), mock.patch.object(run.sys, 'stderr', io.StringIO()):
            code = run.main([sha, '--repo', str(self.repo), '--out', str(self.repo / 'out'), '--no-docs-fast-path', *extra])
        return code, out.getvalue(), read, full.called

    def success(self, text='11/11 gates passed', url=''):
        return {'state': 'success', 'description': text, 'target_url': url}

    def test_a_sha_with_a_gates_success_is_not_run_again_and_the_result_is_printed(self):
        code, out, read, full = self.main(self.merge, {self.merge: self.success(url='https://example.invalid/r')})
        self.assertEqual((code, full, read), (0, False, [self.merge]))
        self.assertIn('already success', out)
        self.assertIn('11/11 gates passed', out)
        self.assertIn('https://example.invalid/r', out)
        self.assertIn('--force', out)

    def test_force_skips_the_lookup_and_runs(self):
        code, out, read, full = self.main(self.merge, {self.merge: self.success()}, '--force')
        self.assertEqual((code, read, full), (2, [], True))

    def test_the_same_tree_on_another_sha_is_reused_and_the_source_is_named(self):
        code, out, read, full = self.main(self.merge, {self.head: self.success()})
        self.assertEqual((code, full), (0, False))
        self.assertEqual(read[0], self.merge)
        self.assertIn(self.head, out)
        self.assertIn(f'tree {self.tree[:12]}', out)
        self.assertIn('same tree', out)
        self.assertIn(f'https://github.com/o/r/commit/{self.head}', out)

    def test_a_different_tree_is_run_normally(self):
        (self.repo / 'main.go').write_text('package main // changed\n')
        self.git('commit', '-q', '-am', 'later')
        later = self.git('rev-parse', 'HEAD')
        code, out, read, full = self.main(later, {self.head: self.success(), self.merge: self.success()})
        self.assertEqual((code, full, read), (2, True, [later]))

    def test_a_failure_on_the_sha_itself_is_run_again_and_not_overridden_by_the_tree(self):
        failed = {'state': 'failure', 'description': '1/2 gates passed', 'target_url': ''}
        code, out, read, full = self.main(self.merge, {self.merge: failed, self.head: self.success()})
        self.assertEqual((code, full, read), (2, True, [self.merge]))

    def test_a_docs_fast_path_success_is_reused_only_for_a_docs_only_target(self):
        docs = self.success(f'{run.DOCS_FAST_PATH_TESTS_LABEL}: 3/3 checks passed; tree={self.tree[:12]}')
        code, out, read, full = self.main(self.merge, {self.head: docs})
        self.assertEqual((code, full), (2, True))
        # A docs-only target (main() decides it from docs_change_set) reuses it and runs nothing.
        out = io.StringIO()
        with mock.patch.object(run, 'docs_change_set', return_value=(self.base, ['docs/a.md'])), \
                mock.patch.object(run, 'gates_status', lambda slug, commit, repo: {self.head: docs}.get(commit)), \
                mock.patch.object(run, 'run_docs_fast_path', side_effect=AssertionError('docs fast path reached')), \
                mock.patch.object(run.sys, 'stdout', out), mock.patch.object(run.sys, 'stderr', io.StringIO()):
            code = run.main([self.merge, '--repo', str(self.repo), '--out', str(self.repo / 'out')])
        self.assertEqual(code, 0)
        self.assertIn(self.head, out.getvalue())

    def test_a_docs_fast_path_success_on_the_sha_itself_does_not_stand_in_for_the_full_gates(self):
        # --no-docs-fast-path asks for the full gates; an earlier fast path success on the same SHA never ran them.
        docs = self.success(f'{run.DOCS_FAST_PATH_TESTS_LABEL}: 3/3 checks passed; tree={self.tree[:12]}')
        code, out, read, full = self.main(self.merge, {self.merge: docs})
        self.assertEqual((code, full, read), (2, True, [self.merge, self.head]))
        # A full gates success on a commit with the same tree still covers it (once per tree).
        code, out, read, full = self.main(self.merge, {self.merge: docs, self.head: self.success()})
        self.assertEqual((code, full, read), (0, False, [self.merge, self.head]))
        self.assertIn(self.head, out)

    def test_a_status_that_cannot_be_read_warns_and_the_run_goes_on(self):
        def unreadable(slug, commit, repo):
            raise run.UsageError('gh api failed: no auth')
        full = mock.Mock(side_effect=run.UsageError('full gates reached'))
        err = io.StringIO()
        with mock.patch.object(run, 'gates_status', unreadable), mock.patch.object(run, 'load_environment', full), \
                mock.patch.object(run, 'toolchain_inputs', return_value=[]), \
                mock.patch.object(run.sys, 'stdout', io.StringIO()), mock.patch.object(run.sys, 'stderr', err):
            code = run.main([self.merge, '--repo', str(self.repo), '--no-docs-fast-path'])
        self.assertEqual((code, full.called), (2, True))
        self.assertIn('running anyway', err.getvalue())

    def test_the_lookup_is_bounded_and_only_gates_mode_does_it(self):
        self.assertEqual(run.same_tree_commits(self.repo, self.merge, self.tree), [self.head])
        self.assertEqual(run.same_tree_commits(self.repo, self.merge, '0' * 40), [])
        self.git('update-ref', '-d', run.DOCS_BASE_REF)
        self.assertEqual(run.same_tree_commits(self.repo, self.merge, self.tree), [])
        self.git('update-ref', run.DOCS_BASE_REF, self.merge)
        code, out, read, full = self.main(self.merge, {self.merge: self.success()}, '--workflows')
        self.assertEqual((read, full), ([], True))

    def test_the_status_description_carries_the_tree_and_still_fits(self):
        tree = 'ab12cd34ef56' + '0' * 28
        state, text = run.status_of({'verdict': 'pass', 'tree': tree, 'attempts': [{'entry': {'gates': [{'name': 'a', 'result': 'pass'}]}}]})
        self.assertEqual(state, 'success')
        self.assertTrue(text.endswith('; tree=ab12cd34ef56'), text)
        state, text = run.status_of({'verdict': 'fail', 'tree': tree, 'reasons': ['x' * 400], 'attempts': [{'entry': {'gates': []}}]})
        self.assertLessEqual(len(text), 140)
        self.assertTrue(text.endswith('; tree=ab12cd34ef56'), text)
        docs = {'mode': 'docs', 'verdict': 'pass', 'tree': tree, 'docs_fast_path': {'checks': [{'result': 'pass'}]}}
        self.assertTrue(run.status_of(docs)[1].startswith(run.DOCS_STATUS_PREFIX))
        self.assertIn('tree=ab12cd34ef56', run.status_of(docs)[1])

    def test_run_py_has_the_precheck_and_force(self):
        source = (HERE / 'run.py').read_text()
        self.assertIn("'--force'", source)
        self.assertIn('existing_gates_result', source)


class DocsFastPathExclusions(unittest.TestCase):
    """Guard (#714, #737): the scan in run.py (the one the docs fast path uses) still finds the docs that tests read,
    and every test file it finds has a runner there, so a change to such a doc runs its tests instead of falling back."""

    def test_every_test_file_naming_a_doc_has_a_fast_path_runner(self):
        self.assertEqual(Path(__file__).resolve(), (HERE.parent.parent / run.SCAN_SKIPPED_FILE).resolve())  # the skipped file is this one
        found = run.markdown_read_by_tests(HERE.parent.parent)
        self.assertIn('src/__tests__/ci-gate-parity.test.ts', found.get('dev_test.md', set()))  # the scan still works
        unknown = sorted({source for sources in found.values() for source in sources if run.docs_test_target(source) is None})
        self.assertEqual(unknown, [], 'these files name a doc but the docs fast path has no runner for them, so a change to '
                         'that doc falls back to the full gates; teach docs_test_target in scripts/host-ci/run.py to run them')

    def test_a_changed_doc_always_maps_to_test_docs_claims(self):
        # #893: the test scans every tracked doc through git ls-files but names only a few of them, so the scan alone
        # picks it only for those few; the fast path adds it as a fixed target for any docs-only change.
        root = HERE.parent.parent
        self.assertEqual(run.DOCS_FIXED_TESTS, (('python', 'scripts/tests/test_docs_claims.py'),))
        self.assertTrue((root / run.DOCS_FIXED_TESTS[0][1]).is_file())
        self.assertIsNotNone(run.docs_test_target(run.DOCS_FIXED_TESTS[0][1]))
        with mock.patch.object(run.shutil, 'which', return_value='/usr/local/bin/tool'):
            for doc in ('README.md', 'docs/not-read-by-any-test.md'):
                with self.subTest(doc=doc):
                    _, targets = run.plan_docs_tests(root, [doc])
                    self.assertIn(('python', 'scripts/tests/test_docs_claims.py'), targets)

    def test_the_exclusion_list_is_sorted_unique_and_names_tracked_files(self):
        excluded = list(run.DOCS_FAST_PATH_EXCLUDED)
        self.assertEqual(excluded, sorted(set(excluded)))
        self.assertIn('docs/fake-register.md', excluded)  # generated from register.json, pinned by a drift test
        tracked = set(subprocess.run(['git', '-C', str(HERE.parent.parent), 'ls-files', '-z', '--', *excluded], check=True,
                                     capture_output=True).stdout.decode().split('\0')) - {''}
        self.assertEqual(sorted(set(excluded) - tracked), [])

    def test_the_scan_finds_path_and_root_literals_and_ignores_fixtures(self):
        with tempfile.TemporaryDirectory() as base, mock.patch.dict(os.environ, GIT_ENV):
            root = Path(base)
            files = {
                'AGENTS.md': '', 'docs/a.md': '', 'docs/b.md': '', 'docs/c.md': '', 'docs/d.md': '', 'tools/README.md': '',
                'internal/x/x_test.go': 'os.ReadFile("../../docs/a.md") // and repoRoot + "/docs/b.md", once "docs/gone.md"\n',
                'scripts/tests/test_y.py': 'read("AGENTS.md"); fixture("README.md"); fixture("handoff.md"); fixture("sub/other.md")\n',
                'src/__tests__/z.test.ts': "read('https://example.invalid/repo/blob/main/docs/c.md')\n",
                'src/app.ts': "read('docs/d.md')\n",  # not a test file
                'node_modules/pkg/test_n.py': "read('docs/d.md')\n",
                'scripts/host-ci/test_host_ci.py': "read('docs/d.md')\n",
            }
            for name, content in files.items():
                (root / name).parent.mkdir(parents=True, exist_ok=True)
                (root / name).write_text(content)
            REAL_RUN(['git', '-C', str(root), 'init', '-q'], check=True)
            REAL_RUN(['git', '-C', str(root), 'add', '-f', '.'], check=True)
            found = run.markdown_read_by_tests(root)
            with_deleted = run.markdown_read_by_tests(root, docs=['docs/gone.md', 'notes.txt'])
        self.assertEqual({doc: sorted(sources) for doc, sources in found.items()}, {
            'AGENTS.md': ['scripts/tests/test_y.py'], 'docs/a.md': ['internal/x/x_test.go'], 'docs/b.md': ['internal/x/x_test.go'],
            'docs/c.md': ['src/__tests__/z.test.ts']})
        self.assertEqual(sorted(with_deleted.pop('docs/gone.md')), ['internal/x/x_test.go'])  # a doc the commit deletes
        self.assertEqual(with_deleted, found)


class MemoryPeak(unittest.TestCase):
    def test_the_peak_is_read_from_the_container_cgroup_and_absence_is_tolerated(self):
        container_id = 'd' * 64
        with tempfile.TemporaryDirectory() as base:
            scope = Path(base) / 'system.slice' / f'docker-{container_id}.scope'
            scope.mkdir(parents=True)
            with mock.patch.object(host_run, 'CGROUP_ROOT', Path(base)):
                self.assertIsNone(host_run.read_memory_peak(container_id))
                (scope / 'memory.peak').write_text('4402341478\n')
                self.assertEqual(host_run.read_memory_peak(container_id), 4402341478)
                (scope / 'memory.peak').write_text('max\n')
                self.assertIsNone(host_run.read_memory_peak(container_id))
        self.assertIsNone(host_run.read_memory_peak(None))
        self.assertIsNone(host_run.read_memory_peak('../../etc'))

    def test_sampling_keeps_the_highest_value_and_survives_a_vanishing_cgroup(self):
        stop = threading.Event()
        readings = iter([1, 5, None, 3])
        def fake_read(_):
            try:
                return next(readings)
            except StopIteration:
                stop.set()
                return None
        with mock.patch.object(host_run, 'read_memory_peak', fake_read), mock.patch.object(host_run, 'PEAK_POLL_SECONDS', 0):
            self.assertEqual(host_run.sample_memory_peak(stop, 'x'), 5)


class Concurrency(unittest.TestCase):
    def test_a_second_run_cannot_take_the_lock_until_the_first_releases_it(self):
        with tempfile.TemporaryDirectory() as base:
            first = host_run.acquire_lock(Path(base))
            self.assertIsNotNone(first)
            self.assertIsNone(host_run.acquire_lock(Path(base)))
            first[0].close()
            again = host_run.acquire_lock(Path(base))
            self.assertIsNotNone(again)
            again[0].close()

    def test_slots_are_mutually_exclusive_and_slot_zero_keeps_the_historic_lock_file(self):
        with tempfile.TemporaryDirectory() as base:
            root = Path(base)
            first = host_run.acquire_lock(root, 2)
            second = host_run.acquire_lock(root, 2)
            self.assertEqual((first[1], second[1]), (0, 1))
            self.assertIsNone(host_run.acquire_lock(root, 2))
            self.assertTrue((root / '.lock').exists() and (root / '.lock-1').exists())
            self.assertFalse((root / '.lock-0').exists())
            # A client from before slots only knows .lock: it is excluded while slot 0 is held, free once released.
            self.assertIsNone(host_run.acquire_lock(root, 1))
            first[0].close()
            reopened = host_run.acquire_lock(root, 1)
            self.assertEqual(reopened[1], 0)
            reopened[0].close()
            second[0].close()

    def test_a_smaller_slot_count_only_uses_its_own_slots(self):
        with tempfile.TemporaryDirectory() as base:
            held = host_run.acquire_lock(Path(base), 1)
            self.assertIsNone(host_run.acquire_lock(Path(base), 1))
            held[0].close()

    def test_the_maintenance_lock_serializes_and_times_out_with_a_clear_status(self):
        with tempfile.TemporaryDirectory() as base:
            root = Path(base)
            with host_run.maintenance_lock(root, 1):
                with mock.patch.object(host_run, 'MAINT_POLL_SECONDS', 0.01), self.assertRaises(host_run.Stop) as stop, \
                        host_run.maintenance_lock(root, 0.05):
                    pass
                self.assertEqual((stop.exception.status, stop.exception.code), ('maintenance_lock_timeout', 1))
            with host_run.maintenance_lock(root, 1):
                pass


class SweepScope(unittest.TestCase):
    """Containers: (id, slot label); an empty label is a leftover of a client older than slots."""
    CONTAINERS = [('aaaaaaaaaaaa', ''), ('bbbbbbbbbbbb', '0'), ('cccccccccccc', '1'), ('dddddddddddd', '2')]

    def sweep(self, slot, root=None):
        removed = []
        def fake_docker(*args, **kwargs):
            if args[0] == 'ps':
                rows = '\n'.join(f'{cid} {label}'.rstrip() for cid, label in self.CONTAINERS) + '\n'
                return subprocess.CompletedProcess(args, 0, stdout=rows, stderr='')
            if args[0] == 'rm':
                removed.append(args[-1])
            return subprocess.CompletedProcess(args, 0, stdout='', stderr='')
        with tempfile.TemporaryDirectory() as base, mock.patch.object(host_run, 'docker', fake_docker), mock.patch.object(host_run, 'say'):
            host_run.sweep(Path(base), 'own', slot)
        return sorted(removed)

    def test_slot_one_removes_only_its_own_containers(self):
        self.assertEqual(self.sweep(1), ['cccccccccccc'])
        self.assertEqual(self.sweep(2), ['dddddddddddd'])

    def test_slot_zero_also_removes_unslotted_legacy_containers(self):
        self.assertEqual(self.sweep(0), ['aaaaaaaaaaaa', 'bbbbbbbbbbbb'])

    def test_the_listing_asks_only_for_labelled_containers(self):
        seen = []
        def fake_docker(*args, **kwargs):
            seen.append(args)
            return subprocess.CompletedProcess(args, 0, stdout='', stderr='')
        with mock.patch.object(host_run, 'docker', fake_docker):
            host_run.slot_containers(1)
        self.assertIn(f'label={host_run.LABEL}', seen[0])

    def test_stale_run_directories_are_removed_but_never_the_own_or_a_fresh_one(self):
        with tempfile.TemporaryDirectory() as base:
            root = Path(base)
            names = {'old': '20200101T000000Z-' + 'a' * 12 + '-0001', 'fresh': '20200101T000000Z-' + 'b' * 12 + '-0002',
                     'own': '20200101T000000Z-' + 'c' * 12 + '-0003'}
            for name in names.values():
                (root / 'run' / name).mkdir(parents=True)
            for key in ('old', 'own'):
                os.utime(root / 'run' / names[key], (1, 1))
            with mock.patch.object(host_run, 'docker', return_value=subprocess.CompletedProcess([], 0, stdout='', stderr='')), mock.patch.object(host_run, 'say'):
                host_run.sweep(root, names['own'], 1)
            self.assertEqual(sorted(p.name for p in (root / 'run').iterdir()), sorted([names['fresh'], names['own']]))


class Retention(unittest.TestCase):
    def test_results_retention_keeps_the_newest_and_runs_still_in_progress(self):
        with tempfile.TemporaryDirectory() as base:
            root = Path(base)
            names = [f'2026010{i}T000000Z-' + 'a' * 12 + f'-000{i}' for i in range(1, 9)]
            with mock.patch.object(host_run, 'RESULTS_KEPT', 3):
                for name in names:
                    (root / 'results' / name).mkdir(parents=True)
                    if name != names[1]:  # the second-oldest run has not written result.json yet and is fresh
                        (root / 'results' / name / 'result.json').write_text('{}')
                host_run.trim_results(root, names[-1])
            self.assertEqual(sorted(p.name for p in (root / 'results').iterdir()), sorted([names[1]] + names[-3:]))

    def test_retention_never_forces_and_skips_images_other_runs_have_marked(self):
        calls = []
        created = {'plinth-ci:' + c * 12: f'2026-01-0{i}' for i, c in enumerate('abcd', 1)}
        def fake_docker(*args, **kwargs):
            calls.append(args)
            if args[:2] == ('image', 'ls'):
                return subprocess.CompletedProcess(args, 0, stdout='\n'.join(created) + '\n', stderr='')
            if args[:2] == ('image', 'inspect'):
                return subprocess.CompletedProcess(args, 0, stdout=created[args[-1]], stderr='')
            return subprocess.CompletedProcess(args, 0, stdout='', stderr='')
        with tempfile.TemporaryDirectory() as base:
            marked = Path(base) / 'run' / ('20260101T000000Z-' + 'e' * 12 + '-0001')
            marked.mkdir(parents=True)
            (marked / host_run.IMAGE_IN_USE).write_text('plinth-ci:' + 'a' * 12)
            with mock.patch.object(host_run, 'docker', fake_docker), mock.patch.object(host_run, 'say'):
                removed = host_run.retain_images('plinth-ci:' + 'd' * 12, 2, Path(base))
        self.assertEqual(removed, ['plinth-ci:' + 'b' * 12])  # keep d (current) + c (newest other); a is marked by a live run
        removals = [call for call in calls if call[0] == 'rmi']
        self.assertEqual(removals, [('rmi', 'plinth-ci:' + 'b' * 12)])  # plain rmi: Docker refuses an image a container uses


class HostSide(unittest.TestCase):
    def test_verdict_requires_every_condition(self):
        passing = {'container_exit_code': 0, 'oom_killed': False, 'timed_out': False,
                   'entry': {'status': 'passed', 'cgroup': {'oom_kill': 0}, 'gates': [{'name': 'go vet', 'result': 'pass'}]}}
        self.assertEqual(host_run.verdict(passing), [])
        for change, expected in (
                ({'container_exit_code': 137}, 'container exit code 137'),
                ({'oom_killed': True}, 'container OOMKilled'),
                ({'timed_out': True}, 'timeout')):
            self.assertIn(expected, host_run.verdict({**passing, **change}))
        oom = json.loads(json.dumps(passing))
        oom['entry']['cgroup']['oom_kill'] = 1
        self.assertIn('cgroup oom_kill counter is not zero', host_run.verdict(oom))
        skipped = json.loads(json.dumps(passing))
        skipped['entry']['gates'].append({'name': 'go test race', 'result': 'not_run'})
        self.assertIn('gate go test race: not_run', host_run.verdict(skipped))
        self.assertIn('no gate results', host_run.verdict({**passing, 'entry': {'status': 'passed'}}))

    def test_remove_tree_refuses_anything_not_directly_below_its_base(self):
        with tempfile.TemporaryDirectory() as base:
            nested = Path(base) / 'a' / 'b'
            nested.mkdir(parents=True)
            with self.assertRaises(RuntimeError):
                host_run.remove_tree(nested, base)
            with self.assertRaises(RuntimeError):
                host_run.remove_tree(Path(base), base)
            host_run.remove_tree(Path(base) / 'a', base)
            self.assertFalse((Path(base) / 'a').exists())


if __name__ == '__main__':
    unittest.main()
