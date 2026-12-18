"""Light hook blocks (#1232): how the installer places them and what the installed hooks do.

Every hook here lives in a temporary directory or a temporary repository; nothing in this
file may point the installer at a real checkout.
"""
import contextlib
import hashlib
import importlib.util
import io
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

SCRIPTS = Path(__file__).parents[1]
INSTALLER = SCRIPTS / "install-local-verification-hook.py"
SPEC = importlib.util.spec_from_file_location("hook", INSTALLER)
hook = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(hook)

SHEBANG = "#!/usr/bin/env bash\n"
SETUP = "# Unrelated existing setup\n"
TAIL = 'printf "tail\\n" >> "$EVENTS"\ncat > "$TAIL_INPUT"\n'
ZERO = "0" * 40
TIP_A, TIP_B, TIP_C = "a" * 40, "b" * 40, "c" * 40
# Assembled from pieces so this file holds no forbidden identifier in plain text.
FORBIDDEN = "/" + "DATA" + "/AppData/app"
# Stands in for scripts/check-public-tree.sh: records its arguments and whatever reaches its stdin.
FAKE_CHECK = '''#!/usr/bin/env bash
printf '%s\\n' "$*" >> "$EVENTS"
cat >> "$CHECK_INPUT"
case " ${FAIL_TIPS:-} " in *" $1 "*) echo "[snapshot] FORBIDDEN in $1" >&2; exit 1 ;; esac
if [ -n "${CANCEL_SIGNAL:-}" ]; then kill -"$CANCEL_SIGNAL" "$PPID"; fi
'''
# Stands in for scripts/verify-local.py --pre-push, the gate block's runner.
FAKE_RUNNER = '''import os, pathlib, sys
HOOK_PROTOCOL = 1
assert sys.argv[1:] == ["--pre-push"]
pathlib.Path("runner-input").write_bytes(sys.stdin.buffer.read())
sys.exit(int(os.environ.get("RUNNER_EXIT", "0")))
'''


def clean_environment(home):
    """For every child process: no inherited GIT_* (this suite also runs inside a pre-push
    hook) and no user or system git configuration, so a core.hooksPath set there can never
    point an installation at a real hooks directory."""
    env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}
    env.pop("XDG_CONFIG_HOME", None)
    env.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1", HOME=str(home),
               ART_AI_ENVIRONMENTS_FILE=str(Path(home) / "no-environments.json"))
    return env


def git(cwd, env, *args):
    return subprocess.run(["git", *args], cwd=cwd, env=env, check=True, capture_output=True, text=True).stdout.strip()


def new_repository(directory, env):
    """A repository with a committer identity; returns its hooks directory."""
    directory.mkdir(parents=True)
    git(directory, env, "init", "-q", "-b", "main")
    for key, value in (("user.name", "Hook Tester"), ("user.email", "tester@example.invalid"),
                       ("commit.gpgsign", "false")):
        git(directory, env, "config", key, value)
    hooks = directory / ".git/hooks"
    hooks.mkdir(exist_ok=True)  # git creates none when it has no template directory
    return hooks


class Workspace(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.env = clean_environment(self.root)
        self.hooks = self.root / "hooks"
        self.hooks.mkdir()

    def install(self, path, name=None, **kwargs):
        """hook.install on a path that must lie inside this test's temporary directory."""
        self.assertIn(self.root, Path(path).absolute().parents)
        with contextlib.redirect_stdout(io.StringIO()) as out:
            changed = hook.install(path, light=name, **kwargs)
        return changed, out.getvalue()


class BlockTextTests(unittest.TestCase):
    def test_each_block_has_its_own_markers_and_runs_no_gate(self):
        self.assertEqual(sorted(hook.LIGHT), ["commit-msg", "pre-push"])
        for name, block in hook.LIGHT.items():
            with self.subTest(name):
                lines = block.splitlines(True)
                self.assertEqual(lines[0], f"# >>> artai-light-{name}:v1:start >>>\n")
                self.assertEqual(lines[-1], f"# <<< artai-light-{name}:v1:end <<<\n")
                self.assertNotIn("artai-local-verification", block)
                for gate in ("verify-local", "pnpm", "go vet", "go test", "go build"):
                    self.assertNotIn(gate, block)
                # A block leaves the shell options of the rest of the hook alone.
                self.assertNotIn("set -", block)
                syntax = subprocess.run(["bash", "-n"], input=SHEBANG + block, text=True, capture_output=True)
                self.assertEqual(syntax.returncode, 0, syntax.stderr)

    def test_block_text_is_pinned(self):
        # Installed hooks carry these bytes. Before changing a block, keep its old text
        # recognized (the way PREVIOUS_BLOCK is for the gate block), then update the digest.
        digests = {"pre-push": "983c53cb568705523b4ce1801c68c7e6b07f577a900495c629a75f93194f1be5", "commit-msg": "95e3062266abbbac49fc21f0e0969dc0c1823363f9dd894d4bcf26bc058dfac7"}
        for name, block in hook.LIGHT.items():
            with self.subTest(name):
                self.assertEqual(hashlib.sha256(block.encode()).hexdigest(), digests[name],
                                 "block changed: keep the old text recognized before updating this digest")


class InstallTests(Workspace):
    def test_preview_install_repeat_and_removal_keep_other_bytes_and_mode(self):
        original = SHEBANG + SETUP + TAIL
        for name, block in hook.LIGHT.items():
            with self.subTest(name):
                path = self.hooks / name
                path.write_text(original)
                path.chmod(0o751)
                changed, preview = self.install(path, name)
                self.assertTrue(changed)
                self.assertIn("+" + block.splitlines(True)[0], preview)
                self.assertTrue(preview.endswith("[hook] dry-run only; use --apply after compatibility checks\n"))
                self.assertEqual(path.read_text(), original)
                changed, output = self.install(path, name, apply=True)
                self.assertTrue(changed)
                self.assertTrue(output.endswith(f"[hook] installed the light {name} block\n"), output)
                self.assertEqual(path.read_text(), SHEBANG + block + SETUP + TAIL)
                self.assertEqual(path.stat().st_mode & 0o777, 0o751)
                self.assertEqual(self.install(path, name, apply=True), (False, "[hook] unchanged\n"))
                changed, preview = self.install(path, name, uninstall=True)
                self.assertTrue(changed)
                self.assertIn("-" + block.splitlines(True)[0], preview)
                self.assertEqual(path.read_text(), SHEBANG + block + SETUP + TAIL)
                changed, output = self.install(path, name, uninstall=True, apply=True)
                self.assertTrue(changed)
                self.assertTrue(output.endswith(f"[hook] removed the light {name} block\n"), output)
                self.assertEqual(path.read_text(), original)
                self.assertEqual(path.stat().st_mode & 0o777, 0o751)
                self.assertEqual(self.install(path, name, uninstall=True, apply=True), (False, "[hook] unchanged\n"))
        self.assertEqual(sorted(entry.name for entry in self.hooks.iterdir()),
                         [".artai-verification-install.lock", "commit-msg", "pre-push"])

    def test_missing_hook_is_created_executable_and_removal_keeps_the_file(self):
        for name, block in hook.LIGHT.items():
            with self.subTest(name):
                path = self.hooks / name
                self.assertEqual(self.install(path, name, uninstall=True, apply=True), (False, "[hook] unchanged\n"))
                changed, preview = self.install(path, name)
                self.assertTrue(changed)
                self.assertIn("--- /dev/null\n", preview)
                self.assertFalse(path.exists())
                self.install(path, name, apply=True)
                self.assertEqual(path.read_text(), SHEBANG + block)
                self.assertEqual(path.stat().st_mode & 0o777, 0o755)
                self.assertEqual(path.stat().st_nlink, 1)
                self.install(path, name, uninstall=True, apply=True)
                self.assertEqual(path.read_text(), SHEBANG)  # the installer never deletes a hook file
                self.assertEqual(path.stat().st_mode & 0o777, 0o755)
        self.assertEqual(sorted(entry.name for entry in self.hooks.iterdir()),
                         [".artai-verification-install.lock", "commit-msg", "pre-push"])

    def test_mixed_newlines_outside_the_block_are_byte_exact(self):
        first, rest = b"#!/bin/bash\n", b"# unrelated CRLF\r\nexit 0\r\n# no final newline"
        for name, block in hook.LIGHT.items():
            with self.subTest(name):
                path = self.hooks / name
                path.write_bytes(first + rest)
                self.install(path, name, apply=True)
                self.assertEqual(path.read_bytes(), first + block.encode() + rest)
                self.install(path, name, uninstall=True, apply=True)
                self.assertEqual(path.read_bytes(), first + rest)

    def test_conflicts_are_not_replaced(self):
        for name, block in hook.LIGHT.items():
            start, end = block.splitlines(True)[0], block.splitlines(True)[-1]
            bad = {
                "expected a Bash": ["#!/bin/sh\nexit 0\n", "", "exit 0\n"],
                "duplicate or incomplete": [SHEBANG + start, SHEBANG + end, SHEBANG + block + block,
                                            SHEBANG + block + start],
                "block changed": [SHEBANG + block.replace("scripts/check-", "scripts/skip-"),
                                  SHEBANG + end + start],
                "unrecognized light": [SHEBANG + f"# >>> artai-light-{name}:v2:start >>>\n"],
            }
            for reason, originals in bad.items():
                for original in originals:
                    for uninstall in (False, True):
                        with self.subTest(name=name, reason=reason, original=original[-60:], uninstall=uninstall):
                            path = self.hooks / name
                            path.write_text(original)
                            with self.assertRaisesRegex(ValueError, reason):
                                self.install(path, name, uninstall=uninstall, apply=True)
                            self.assertEqual(path.read_text(), original)

    def test_symlink_and_missing_hooks_directory_are_refused(self):
        target = self.root / "target"
        target.write_text(SHEBANG)
        for name in hook.LIGHT:
            with self.subTest(name):
                path = self.hooks / name
                path.symlink_to(target)
                with self.assertRaisesRegex(ValueError, f"expected a regular {name} hook"):
                    self.install(path, name, apply=True)
                path.unlink()
                path.symlink_to(self.root / "nowhere")
                with self.assertRaisesRegex(ValueError, f"expected a regular {name} hook"):
                    self.install(path, name, apply=True)
                with self.assertRaisesRegex(ValueError, "hooks directory does not exist"):
                    self.install(self.root / "absent" / name, name, apply=True)
        self.assertEqual(target.read_text(), SHEBANG)
        self.assertFalse((self.root / "nowhere").exists())
        self.assertFalse((self.root / "absent").exists())

    def test_hook_that_appears_while_installing_is_not_overwritten(self):
        foreign = "#!/bin/sh\n# written by something else\n"
        real_chmod, real_link = os.chmod, os.link
        for name in hook.LIGHT:
            path = self.hooks / name

            def appears_before_the_last_check(target, mode):
                real_chmod(target, mode)
                path.write_text(foreign)

            def appears_after_the_last_check(source, target):
                path.write_text(foreign)
                real_link(source, target)

            for moment, patched in (("chmod", appears_before_the_last_check), ("link", appears_after_the_last_check)):
                with self.subTest(name=name, moment=moment):
                    with mock.patch.object(hook.os, moment, patched), \
                            self.assertRaisesRegex(ValueError, "hook changed during preparation; no hook changed"):
                        self.install(path, name, apply=True)
                    self.assertEqual(path.read_text(), foreign)
                    path.unlink()
        self.assertEqual([entry.name for entry in self.hooks.iterdir()], [".artai-verification-install.lock"])

    def test_gate_block_and_light_block_install_and_leave_in_either_order(self):
        path, light = self.hooks / "pre-push", hook.LIGHT["pre-push"]
        suffix = "\n" + TAIL
        original = SHEBANG + SETUP + hook.LEGACY + suffix
        both = SHEBANG + light + SETUP + hook.BLOCK + suffix
        path.write_text(original)
        path.chmod(0o751)
        # Gate block first.
        self.assertTrue(self.install(path, apply=True)[0])
        self.assertTrue(self.install(path, "pre-push", apply=True)[0])
        self.assertEqual(path.read_text(), both)
        self.assertEqual(self.install(path, apply=True), (False, "[hook] unchanged\n"))
        self.assertEqual(self.install(path, "pre-push", apply=True), (False, "[hook] unchanged\n"))
        self.install(path, uninstall=True, apply=True)
        self.assertEqual(path.read_text(), SHEBANG + light + SETUP + hook.LEGACY + suffix)
        self.install(path, "pre-push", uninstall=True, apply=True)
        self.assertEqual(path.read_text(), original)
        # Light block first.
        self.install(path, "pre-push", apply=True)
        self.install(path, apply=True)
        self.assertEqual(path.read_text(), both)
        self.install(path, "pre-push", uninstall=True, apply=True)
        self.assertEqual(path.read_text(), SHEBANG + SETUP + hook.BLOCK + suffix)
        self.install(path, uninstall=True, apply=True)
        self.assertEqual(path.read_text(), original)
        self.assertEqual(path.stat().st_mode & 0o777, 0o751)
        # The earlier gate block text still migrates with the light block in place.
        path.write_text(SHEBANG + light + SETUP + hook.PREVIOUS_BLOCK + suffix)
        self.install(path, apply=True)
        self.assertEqual(path.read_text(), both)

    def test_neither_block_needs_the_other(self):
        path = self.hooks / "pre-push"
        path.write_text(SHEBANG + "exit 0\n")
        self.install(path, "pre-push", apply=True)  # no gate block, no legacy gates
        installed = path.read_text()
        self.assertEqual(installed, SHEBANG + hook.LIGHT["pre-push"] + "exit 0\n")
        with self.assertRaisesRegex(ValueError, "expected one exact legacy gate block"):
            self.install(path, apply=True)  # the gate installer keeps its own precondition
        self.assertEqual(path.read_text(), installed)


class PrePushRunTests(Workspace):
    """The installed pre-push hook, run directly with a stand-in check script."""

    def setUp(self):
        super().setUp()
        self.repo = self.root / "repo"
        new_repository(self.repo, self.env)
        self.check = self.repo / "scripts/check-public-tree.sh"
        self.check.parent.mkdir()
        self.check.write_text(FAKE_CHECK)
        git(self.repo, self.env, "add", "scripts/check-public-tree.sh")
        self.path = self.hooks / "pre-push"
        self.path.write_text(SHEBANG + SETUP + TAIL)
        self.path.chmod(0o755)
        self.install(self.path, "pre-push", apply=True)
        self.scratch = self.root / "scratch"
        self.scratch.mkdir()
        self.env.update(EVENTS=str(self.root / "events"), TAIL_INPUT=str(self.root / "tail-input"),
                        CHECK_INPUT=str(self.root / "check-input"), TMPDIR=str(self.scratch))

    def run_hook(self, data, **extra):
        for name in ("events", "tail-input", "check-input"):
            (self.root / name).unlink(missing_ok=True)
        (self.repo / "runner-input").unlink(missing_ok=True)
        return subprocess.run([str(self.path)], cwd=self.repo, env={**self.env, **extra},
                              input=data, text=True, capture_output=True)

    def events(self):
        path = self.root / "events"
        return path.read_text().splitlines() if path.exists() else []

    def test_each_distinct_tip_is_checked_once_and_the_input_reaches_the_rest_of_the_hook(self):
        data = (f"refs/heads/one {TIP_A} refs/heads/one {ZERO}\n"
                f"refs/heads/two {TIP_B} refs/heads/two {TIP_A}\n"
                f"refs/tags/v1 {TIP_A} refs/tags/v1 {ZERO}\n"
                f"(delete) {ZERO} refs/heads/gone {TIP_C}\n")
        result = self.run_hook(data)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.events(), [TIP_A, TIP_B, "tail"])
        self.assertEqual((self.root / "tail-input").read_text(), data)
        self.assertEqual((self.root / "check-input").read_text(), "")  # the check never reads the push input
        self.assertEqual(list(self.scratch.iterdir()), [])

    def test_delete_only_and_empty_pushes_run_no_check(self):
        every = f"{ZERO} {'0' * 64} {TIP_A} {TIP_B} {TIP_C}"
        for data in (f"(delete) {ZERO} refs/heads/gone {TIP_C}\n",
                     f"(delete) {ZERO} refs/heads/a {TIP_A}\n(delete) {ZERO} refs/tags/b {TIP_B}\n",
                     f"(delete) {'0' * 64} refs/heads/sha256 {'c' * 64}\n", ""):
            with self.subTest(data=data):
                result = self.run_hook(data, FAIL_TIPS=every)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(self.events(), ["tail"])
                self.assertEqual((self.root / "tail-input").read_text(), data)

    def test_failed_check_stops_the_push_and_the_rest_of_the_hook(self):
        data = "".join(f"refs/heads/{tip[0]} {tip} refs/heads/{tip[0]} {ZERO}\n" for tip in (TIP_A, TIP_B, TIP_C))
        result = self.run_hook(data, FAIL_TIPS=TIP_B)
        self.assertEqual(result.returncode, 1)
        self.assertEqual(self.events(), [TIP_A, TIP_B])
        self.assertIn(f"[pre-push] public tree check failed for {TIP_B}; only the pushed tips are checked", result.stderr)
        # A follow-up commit would clean the tip and still publish the earlier commit.
        self.assertIn("amend or rebase them", result.stderr)
        self.assertFalse((self.root / "tail-input").exists())
        self.assertEqual(list(self.scratch.iterdir()), [])

    def test_untracked_or_missing_check_script_is_skipped_with_a_notice(self):
        notice = "[pre-push] scripts/check-public-tree.sh is not tracked in this worktree; public tree check skipped\n"
        data = f"refs/heads/one {TIP_A} refs/heads/one {ZERO}\n"
        git(self.repo, self.env, "rm", "-q", "--cached", "scripts/check-public-tree.sh")
        for state in ("untracked draft", "missing"):
            with self.subTest(state):
                if state == "missing":
                    self.check.unlink()
                result = self.run_hook(data, FAIL_TIPS=TIP_A)
                self.assertEqual((result.returncode, result.stderr), (0, notice))
                self.assertEqual(self.events(), ["tail"])
                self.assertEqual((self.root / "tail-input").read_text(), data)
                self.assertEqual(list(self.scratch.iterdir()), [])

    def test_cancellation_exits_nonzero_without_the_rest_of_the_hook(self):
        data = f"refs/heads/one {TIP_A} refs/heads/one {ZERO}\nrefs/heads/two {TIP_B} refs/heads/two {ZERO}\n"
        for signal, code in (("HUP", 129), ("INT", 130), ("TERM", 143)):
            with self.subTest(signal):
                result = self.run_hook(data, CANCEL_SIGNAL=signal)
                self.assertEqual(result.returncode, code, result.stderr)
                self.assertEqual(self.events(), [TIP_A])
                self.assertFalse((self.root / "tail-input").exists())
                self.assertEqual(list(self.scratch.iterdir()), [])

    def test_block_works_where_errexit_and_nounset_are_already_on(self):
        self.path.write_text(SHEBANG + "set -euo pipefail\n" + hook.LIGHT["pre-push"] + TAIL)
        data = f"refs/heads/one {TIP_A} refs/heads/one {ZERO}\n(delete) {ZERO} refs/heads/gone {TIP_C}\n"
        result = self.run_hook(data)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.events(), [TIP_A, "tail"])
        self.assertEqual((self.root / "tail-input").read_text(), data)
        self.assertEqual(self.run_hook(data, FAIL_TIPS=TIP_A).returncode, 1)
        self.assertEqual(self.events(), [TIP_A])

    def test_light_block_and_gate_block_share_one_hook(self):
        (self.repo / "scripts/verify-local.py").write_text(FAKE_RUNNER)
        git(self.repo, self.env, "add", "scripts/verify-local.py")
        self.path.write_text(SHEBANG + SETUP + hook.LEGACY + "\n" + TAIL)
        self.install(self.path, apply=True)
        self.install(self.path, "pre-push", apply=True)
        data = f"refs/heads/one {TIP_A} refs/heads/one {ZERO}\nrefs/heads/two {TIP_B} refs/heads/two {TIP_A}\n"
        result = self.run_hook(data)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.events(), [TIP_A, TIP_B, "tail"])
        self.assertEqual((self.repo / "runner-input").read_text(), data)
        self.assertEqual((self.root / "tail-input").read_text(), data)
        self.assertEqual(list(self.scratch.iterdir()), [])
        # A failed light check stops the gates and the rest of the hook.
        self.assertEqual(self.run_hook(data, FAIL_TIPS=TIP_A).returncode, 1)
        self.assertEqual(self.events(), [TIP_A])
        self.assertFalse((self.repo / "runner-input").exists())
        # A failed gate still stops the push after the light check passed.
        self.assertEqual(self.run_hook(data, RUNNER_EXIT="9").returncode, 9)
        self.assertEqual(self.events(), [TIP_A, TIP_B])
        self.assertEqual(list(self.scratch.iterdir()), [])
        # Without its light block the hook runs the gates only.
        self.install(self.path, "pre-push", uninstall=True, apply=True)
        self.assertEqual(self.run_hook(data, FAIL_TIPS=TIP_A).returncode, 0)
        self.assertEqual(self.events(), ["tail"])
        self.assertEqual((self.repo / "runner-input").read_text(), data)


class RealPushTests(Workspace):
    """git push through the installed hook, with the repository's own check scripts."""

    def setUp(self):
        super().setUp()
        self.work = self.root / "work"
        hooks = new_repository(self.work, self.env)
        (self.work / "scripts").mkdir()
        for name in ("check-public-tree.sh", "make-public-snapshot.py", "public-snapshot.exclude",
                     "local_environments.py"):
            shutil.copy2(SCRIPTS / name, self.work / "scripts" / name)
        (self.work / "README.md").write_text("clean\n")
        git(self.work, self.env, "add", "-A")
        git(self.work, self.env, "commit", "-q", "-m", "seed")
        git(self.root, self.env, "init", "-q", "--bare", "remote.git")
        git(self.work, self.env, "remote", "add", "origin", str(self.root / "remote.git"))
        self.install(hooks / "pre-push", "pre-push", apply=True)

    def push(self, *refspecs):
        result = subprocess.run(["git", "push", "-q", "origin", *refspecs], cwd=self.work, env=self.env,
                                capture_output=True, text=True)
        return result.returncode, result.stdout + result.stderr

    def remote_ref(self, name):
        result = subprocess.run(["git", "--git-dir", str(self.root / "remote.git"), "rev-parse", "-q", "--verify", name],
                                env=self.env, capture_output=True, text=True)
        return result.stdout.strip() or None

    def test_clean_tip_is_pushed(self):
        code, output = self.push("main")
        self.assertEqual(code, 0, output)
        self.assertEqual(self.remote_ref("refs/heads/main"), git(self.work, self.env, "rev-parse", "HEAD"))

    def test_forbidden_content_stops_the_push(self):
        self.assertEqual(self.push("main")[0], 0)
        pushed = self.remote_ref("refs/heads/main")
        (self.work / "notes.md").write_text("deploy to " + FORBIDDEN + "\n")
        git(self.work, self.env, "add", "notes.md")
        git(self.work, self.env, "commit", "-q", "-m", "leak")
        tip = git(self.work, self.env, "rev-parse", "HEAD")
        for refspec in ("main", "main:refs/heads/other"):
            with self.subTest(refspec):
                code, output = self.push(refspec)
                self.assertNotEqual(code, 0)
                self.assertIn("FORBIDDEN", output)
                self.assertIn(f"[pre-push] public tree check failed for {tip}; ", output)
        self.assertEqual(self.remote_ref("refs/heads/main"), pushed)
        self.assertIsNone(self.remote_ref("refs/heads/other"))

    def test_tag_on_a_tree_or_blob_is_refused_with_its_own_reason(self):
        git(self.work, self.env, "tag", "-a", "-m", "on a commit", "v-commit")
        tree = git(self.work, self.env, "rev-parse", "HEAD^{tree}")
        blob = git(self.work, self.env, "rev-parse", "HEAD:README.md")
        git(self.work, self.env, "tag", "-a", "-m", "on a tree", "v-tree", tree)
        git(self.work, self.env, "tag", "-a", "-m", "on a blob", "v-blob", blob)
        git(self.work, self.env, "tag", "v-light-tree", tree)
        code, output = self.push("main", "v-commit")
        self.assertEqual(code, 0, output)
        self.assertIsNotNone(self.remote_ref("refs/tags/v-commit"))
        for name in ("v-tree", "v-blob", "v-light-tree"):
            with self.subTest(name):
                tip = git(self.work, self.env, "rev-parse", name)
                code, output = self.push(name)
                self.assertNotEqual(code, 0)
                self.assertIn(f"[pre-push] refs/tags/{name} ({tip}) does not point to a commit, "
                              "so the public tree check cannot run", output)
                self.assertIn("--light pre-push --uninstall --apply", output)
                # Refused before the check script, so its confusing revision error never shows.
                self.assertNotIn("[snapshot]", output)
                self.assertNotIn("public tree check failed", output)
                self.assertIsNone(self.remote_ref(f"refs/tags/{name}"))

    def test_delete_only_push_is_not_checked(self):
        self.assertEqual(self.push("main", "main:refs/heads/topic")[0], 0)
        self.assertIsNotNone(self.remote_ref("refs/heads/topic"))
        # From here on every check fails; the script stays tracked.
        (self.work / "scripts/check-public-tree.sh").write_text("#!/usr/bin/env bash\necho 'check ran' >&2\nexit 1\n")
        code, output = self.push(":refs/heads/topic")
        self.assertEqual(code, 0, output)
        self.assertNotIn("check ran", output)
        self.assertIsNone(self.remote_ref("refs/heads/topic"))
        git(self.work, self.env, "commit", "-q", "--allow-empty", "-m", "next")
        code, output = self.push("main")
        self.assertNotEqual(code, 0)
        self.assertIn("check ran", output)


class RealCommitTests(Workspace):
    """git commit through the installed hook, with the repository's own check script."""

    def setUp(self):
        super().setUp()
        self.work = self.root / "work"
        hooks = new_repository(self.work, self.env)
        self.checker = self.work / "scripts/check-commit-message.py"
        self.checker.parent.mkdir()
        shutil.copy2(SCRIPTS / "check-commit-message.py", self.checker)
        git(self.work, self.env, "add", "-A")
        git(self.work, self.env, "commit", "-q", "-m", "seed")
        self.path = hooks / "commit-msg"
        self.install(self.path, "commit-msg", apply=True)
        # Unrelated content after the block: keeps what the hook was given.
        self.path.write_text(self.path.read_text() + 'cp "$1" "$SEEN_MESSAGE"\n')
        self.env["SEEN_MESSAGE"] = str(self.root / "seen-message")

    def commit(self, *args, **extra):
        return subprocess.run(["git", "commit", "-q", *args], cwd=self.work, env={**self.env, **extra},
                              capture_output=True, text=True)

    def head(self):
        return git(self.work, self.env, "rev-parse", "HEAD")

    def test_commit_without_the_trailer_is_rejected(self):
        before = self.head()
        result = self.commit("--allow-empty", "-m", "feat: add a hook")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('[commit-msg] rejected: no "Issue: #N" trailer at the end; add a last line', result.stderr)
        self.assertEqual(self.head(), before)
        self.assertFalse((self.root / "seen-message").exists())
        result = self.commit("--allow-empty", "-m", "feat: add a hook", "-m", "Issue: #12")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotEqual(self.head(), before)
        self.assertEqual((self.root / "seen-message").read_text(), "feat: add a hook\n\nIssue: #12\n")

    def test_commit_with_a_closing_keyword_is_rejected(self):
        before = self.head()
        result = self.commit("--allow-empty", "-m", "feat: add a hook", "-m", "Fixes #12", "-m", "Issue: #12")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('[commit-msg] rejected: closing keyword "Fixes #12" closes that issue on merge', result.stderr)
        self.assertEqual(self.head(), before)
        for subject in ("fix: repair the hook", "fix(scripts): repair the hook"):
            with self.subTest(subject):
                result = self.commit("--allow-empty", "-m", subject, "-m", "Issue: #12")
                self.assertEqual(result.returncode, 0, result.stderr)

    def test_verbose_commit_judges_the_message_and_not_the_diff(self):
        editor = self.root / "editor.sh"
        editor.write_text('#!/bin/sh\n{ printf \'%s\' "$MESSAGE"; cat "$1"; } > "$1.new" && mv "$1.new" "$1"\n')
        editor.chmod(0o755)
        (self.work / "notes.md").write_text("Fixes #12\nIssue: #9\n")
        git(self.work, self.env, "add", "notes.md")
        before = self.head()
        # The Issue line in the diff is not the message's trailer.
        result = self.commit("-v", GIT_EDITOR=str(editor), MESSAGE="feat: add notes\n\n")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('rejected: no "Issue: #N" trailer', result.stderr)
        self.assertNotIn("closing keyword", result.stderr)
        self.assertEqual(self.head(), before)
        # The closing keyword in the diff is not the message's either.
        result = self.commit("-v", GIT_EDITOR=str(editor), MESSAGE="feat: add notes\n\nIssue: #12\n")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(git(self.work, self.env, "log", "-1", "--format=%B"), "feat: add notes\n\nIssue: #12")
        seen = (self.root / "seen-message").read_text()
        self.assertIn("\n# ------------------------ >8 ------------------------\n", seen)
        self.assertIn("\n+Fixes #12\n+Issue: #9\n", seen)

    def test_text_below_a_scissors_line_given_with_m_is_searched(self):
        # git keeps it in the commit: without the hook this commit would close #13 on merge.
        before = self.head()
        text = "feat: add a hook\n\nIssue: #12\n# ------------------------ >8 ------------------------\nFixes #13"
        result = self.commit("--allow-empty", "-m", text)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('[commit-msg] rejected: closing keyword "Fixes #13"', result.stderr)
        self.assertEqual(self.head(), before)
        result = self.commit("--allow-empty", "-m", text.replace("Fixes", "Refs"))
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("\nRefs #13", git(self.work, self.env, "log", "-1", "--format=%B"))

    def test_merge_and_autosquash_commits_are_let_through(self):
        git(self.work, self.env, "checkout", "-q", "-b", "topic")
        self.assertEqual(self.commit("--allow-empty", "-m", "feat: topic work", "-m", "Issue: #12").returncode, 0)
        git(self.work, self.env, "checkout", "-q", "main")
        git(self.work, self.env, "merge", "-q", "--no-ff", "--no-commit", "topic")
        result = self.commit("--no-edit")  # git's own merge message, no trailer
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(len(git(self.work, self.env, "rev-list", "--parents", "-n", "1", "HEAD").split()), 3)
        self.assertTrue((self.root / "seen-message").read_text().startswith("Merge branch 'topic'"))
        for option in ("--fixup", "--squash"):
            with self.subTest(option):
                result = self.commit("--allow-empty", "--no-edit", option, "HEAD~1")
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertTrue((self.root / "seen-message").read_text().startswith(option[2:] + "! "))

    def test_worktree_without_the_tracked_checker_is_skipped_with_a_notice(self):
        notice = "[commit-msg] scripts/check-commit-message.py is not tracked in this worktree; commit message check skipped"
        git(self.work, self.env, "rm", "-q", "scripts/check-commit-message.py")
        result = self.commit("-m", "chore: a branch from before the checker")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(notice, result.stderr)
        # An untracked draft of the script is not run.
        self.checker.parent.mkdir(exist_ok=True)
        self.checker.write_text("raise SystemExit(1)\n")
        result = self.commit("--allow-empty", "-m", "chore: still no trailer")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(notice, result.stderr)


class CommandLineTests(Workspace):
    def setUp(self):
        super().setUp()
        self.work = self.root / "work"
        self.git_hooks = new_repository(self.work, self.env)

    def cli(self, *args):
        # The installer finds its target from the current directory: it must be the temporary repository.
        self.assertEqual(Path(git(self.work, self.env, "rev-parse", "--show-toplevel")).resolve(), self.work)
        return subprocess.run([sys.executable, str(INSTALLER), *args], cwd=self.work, env=self.env,
                              capture_output=True, text=True)

    def test_light_option_previews_by_default_and_writes_with_apply(self):
        for name in sorted(hook.LIGHT):
            with self.subTest(name):
                path = self.git_hooks / name
                for preview in (self.cli("--light", name), self.cli("--light", name, "--dry-run")):
                    self.assertEqual(preview.returncode, 0, preview.stderr)
                    self.assertIn(f"+++ {path}\n", preview.stdout)
                    self.assertTrue(preview.stdout.endswith("[hook] dry-run only; use --apply after compatibility checks\n"))
                    self.assertFalse(path.exists())
                result = self.cli("--light", name, "--apply")
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertTrue(result.stdout.endswith(f"[hook] installed the light {name} block\n"))
                self.assertEqual(path.read_text(), SHEBANG + hook.LIGHT[name])
                self.assertEqual(self.cli("--light", name, "--apply").stdout, "[hook] unchanged\n")
        # Removing one light block: preview first, then only that hook changes.
        self.cli("--light", "commit-msg", "--uninstall")
        self.assertEqual((self.git_hooks / "commit-msg").read_text(), SHEBANG + hook.LIGHT["commit-msg"])
        result = self.cli("--light", "commit-msg", "--uninstall", "--apply")
        self.assertTrue(result.stdout.endswith("[hook] removed the light commit-msg block\n"), result.stderr)
        self.assertEqual((self.git_hooks / "commit-msg").read_text(), SHEBANG)
        self.assertEqual((self.git_hooks / "pre-push").read_text(), SHEBANG + hook.LIGHT["pre-push"])

    def test_without_the_light_option_the_gate_block_is_the_target(self):
        result = self.cli("--apply")
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(result.stderr, "[hook] expected an existing regular pre-push hook\n")
        self.assertFalse((self.git_hooks / "pre-push").exists())
        (self.git_hooks / "pre-push").write_text(SHEBANG + hook.LEGACY)
        result = self.cli()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("+    python3 scripts/verify-local.py --pre-push", result.stdout)
        self.assertNotIn("artai-light", result.stdout)
        self.assertEqual((self.git_hooks / "pre-push").read_text(), SHEBANG + hook.LEGACY)

    def test_unknown_light_name_is_a_usage_error(self):
        result = self.cli("--light", "pre-commit", "--apply")
        self.assertEqual(result.returncode, 2)
        self.assertFalse((self.git_hooks / "pre-commit").exists())

    def test_configured_hooks_path_is_followed(self):
        git(self.work, self.env, "config", "core.hooksPath", "custom-hooks")
        (self.work / "custom-hooks").mkdir()
        result = self.cli("--light", "commit-msg", "--apply")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.work / "custom-hooks/commit-msg").read_text(), SHEBANG + hook.LIGHT["commit-msg"])
        self.assertFalse((self.git_hooks / "commit-msg").exists())


if __name__ == "__main__":
    unittest.main()
