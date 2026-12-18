#!/usr/bin/env python3
"""Preview/install the repository-owned local gate block or a light block; never edit other hook blocks."""
import argparse
import difflib
import fcntl
import os
from pathlib import Path
import stat
import subprocess
import tempfile

START = "# >>> artai-local-verification:v1:start >>>\n"
END = "# <<< artai-local-verification:v1:end <<<\n"
LEGACY = '''# Local seven-gate checks run before pushes; remote CI remains required.
# Never bypass hooks. Follow the project's verification policy.
set -euo pipefail
echo "[pre-push] running local CI (seven gates)..."
pnpm exec tsc --noEmit
pnpm test
pnpm build
go vet ./...
go test -count=1 ./...
CGO_ENABLED=1 go test -race -count=1 ./...
CGO_ENABLED=0 go build -trimpath -o /dev/null ./cmd/art-ai
echo "[pre-push] local CI green."
'''
BLOCK = START + '''# Any hook content above remains authoritative. CI always runs independently.
set -euo pipefail
artai_push_input=$(mktemp "${TMPDIR:-/tmp}/artai-pre-push.XXXXXX") || exit 1
cat > "$artai_push_input" || { rm -f "$artai_push_input"; exit 1; }
# Keep a separate open descriptor for later unrelated hook commands.
exec < "$artai_push_input"
(
  trap 'rm -f "$artai_push_input"' EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM
  if [ -f scripts/verify-local.py ] &&
     git ls-files --error-unmatch -- scripts/verify-local.py >/dev/null 2>&1 &&
     grep -qx 'HOOK_PROTOCOL = 1' scripts/verify-local.py; then
    python3 scripts/verify-local.py --pre-push < "$artai_push_input" || exit $?
  else
    # Older worktrees and untracked/unsupported drafts keep full checks.
    echo "[pre-push] running local CI (seven gates; legacy worktree)..."
    pnpm exec tsc --noEmit || exit $?
    pnpm test || exit $?
    pnpm build || exit $?
    go vet ./... || exit $?
    go test -count=1 ./... || exit $?
    CGO_ENABLED=1 go test -race -count=1 ./... || exit $?
    CGO_ENABLED=0 go build -trimpath -o /dev/null ./cmd/art-ai || exit $?
    echo "[pre-push] local CI green."
  fi
) || exit $?
unset artai_push_input
''' + END
# Frozen: the exact bytes this script installed before the first comment line
# of BLOCK was reworded. Hooks installed back then still carry them, so this
# text is only recognized and migrated; never edit it or derive it from BLOCK.
PREVIOUS_BLOCK = '''# >>> artai-local-verification:v1:start >>>
# SpecGit guard above remains authoritative. CI always runs independently.
set -euo pipefail
artai_push_input=$(mktemp "${TMPDIR:-/tmp}/artai-pre-push.XXXXXX") || exit 1
cat > "$artai_push_input" || { rm -f "$artai_push_input"; exit 1; }
# Keep a separate open descriptor for later unrelated hook commands.
exec < "$artai_push_input"
(
  trap 'rm -f "$artai_push_input"' EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM
  if [ -f scripts/verify-local.py ] &&
     git ls-files --error-unmatch -- scripts/verify-local.py >/dev/null 2>&1 &&
     grep -qx 'HOOK_PROTOCOL = 1' scripts/verify-local.py; then
    python3 scripts/verify-local.py --pre-push < "$artai_push_input" || exit $?
  else
    # Older worktrees and untracked/unsupported drafts keep full checks.
    echo "[pre-push] running local CI (seven gates; legacy worktree)..."
    pnpm exec tsc --noEmit || exit $?
    pnpm test || exit $?
    pnpm build || exit $?
    go vet ./... || exit $?
    go test -count=1 ./... || exit $?
    CGO_ENABLED=1 go test -race -count=1 ./... || exit $?
    CGO_ENABLED=0 go build -trimpath -o /dev/null ./cmd/art-ai || exit $?
    echo "[pre-push] local CI green."
  fi
) || exit $?
unset artai_push_input
# <<< artai-local-verification:v1:end <<<
'''

BASH_SHEBANGS = ("#!/usr/bin/env bash\n", "#!/bin/bash\n")
# Light blocks (--light NAME, #1232): one per hook, each with its own markers. They never
# run scripts/verify-local.py and need no gate block; the rules live in tracked scripts.
# Installed hooks carry these bytes: a reworded block must keep its old text recognized.
LIGHT = {
    "pre-push": '''# >>> artai-light-pre-push:v1:start >>>
# Light check, no local gates: scripts/check-public-tree.sh on every pushed tip (not on the commits below it).
artai_light_push_input=$(mktemp "${TMPDIR:-/tmp}/artai-light-pre-push.XXXXXX") || exit 1
cat > "$artai_light_push_input" || { rm -f "$artai_light_push_input"; exit 1; }
# Keep a separate open descriptor for the rest of this hook.
exec < "$artai_light_push_input"
(
  trap 'rm -f "$artai_light_push_input"' EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM
  if [ -f scripts/check-public-tree.sh ] &&
     git ls-files --error-unmatch -- scripts/check-public-tree.sh >/dev/null 2>&1; then
    artai_light_seen=" "
    while read -r artai_light_ref artai_light_tip _ || [ -n "$artai_light_ref" ]; do
      # A deleted ref has an all-zero local tip: nothing to check.
      case "$artai_light_tip" in *[!0]*) ;; *) continue ;; esac
      case "$artai_light_seen" in *" $artai_light_tip "*) continue ;; esac
      artai_light_seen="$artai_light_seen$artai_light_tip "
      # A tag on a tree or a blob has no commit, so there is no commit tree to check.
      if git cat-file -e "$artai_light_tip" 2>/dev/null &&
         ! git rev-parse -q --verify "$artai_light_tip^{commit}" >/dev/null; then
        echo "[pre-push] $artai_light_ref ($artai_light_tip) does not point to a commit, so the public tree check cannot run and the push is refused; point the ref at a commit, or check that object by hand and push it with this block removed (python3 scripts/install-local-verification-hook.py --light pre-push --uninstall --apply)" >&2
        exit 1
      fi
      bash scripts/check-public-tree.sh "$artai_light_tip" < /dev/null || {
        echo "[pre-push] public tree check failed for $artai_light_tip; only the pushed tips are checked, so take what it reports above out of the unpushed commits themselves (amend or rebase them: a follow-up commit would still publish the earlier one), then push again" >&2
        exit 1
      }
    done < "$artai_light_push_input"
  else
    echo "[pre-push] scripts/check-public-tree.sh is not tracked in this worktree; public tree check skipped" >&2
  fi
) || exit $?
unset artai_light_push_input
# <<< artai-light-pre-push:v1:end <<<
''',
    "commit-msg": '''# >>> artai-light-commit-msg:v1:start >>>
# Light check: Issue trailer and no closing keyword; the rules live in the tracked script.
if [ -f scripts/check-commit-message.py ] &&
   git ls-files --error-unmatch -- scripts/check-commit-message.py >/dev/null 2>&1; then
  python3 scripts/check-commit-message.py "$1" || exit $?
else
  echo "[commit-msg] scripts/check-commit-message.py is not tracked in this worktree; commit message check skipped" >&2
fi
# <<< artai-light-commit-msg:v1:end <<<
''',
}


def proposed(original, uninstall=False):
    if not original.startswith(BASH_SHEBANGS):
        raise ValueError("expected the existing Bash pre-push hook; preserve unsupported hooks")
    count_start, count_end = original.count(START), original.count(END)
    if count_start or count_end:
        if (count_start, count_end) != (1, 1):
            raise ValueError("duplicate or incomplete Plinth block; no hook changed")
        first, last = original.index(START), original.index(END) + len(END)
        if last <= first or original[first:last] not in (BLOCK, PREVIOUS_BLOCK):
            raise ValueError("Plinth block changed; review it before any replacement")
        if LEGACY in original:
            raise ValueError("both legacy and Plinth gates exist; no hook changed")
        return original[:first] + (LEGACY if uninstall else BLOCK) + original[last:]
    if "artai-local-verification:" in original:
        raise ValueError("unrecognized Plinth marker; no hook changed")
    if original.count(LEGACY) != 1:
        raise ValueError("expected one exact legacy gate block; no hook changed")
    return original if uninstall else original.replace(LEGACY, BLOCK, 1)


def proposed_light(original, name, uninstall=False):
    """The hook text with this light block added or removed; original is None for a missing hook."""
    block = LIGHT[name]
    start, end = block[:block.index("\n") + 1], block[block.rindex("\n", 0, -1) + 1:]
    if original is None:
        return None if uninstall else BASH_SHEBANGS[0] + block
    if not original.startswith(BASH_SHEBANGS):
        raise ValueError(f"expected a Bash {name} hook; preserve unsupported hooks")
    count_start, count_end = original.count(start), original.count(end)
    if count_start or count_end:
        if (count_start, count_end) != (1, 1):
            raise ValueError(f"duplicate or incomplete light {name} block; no hook changed")
        first, last = original.index(start), original.index(end) + len(end)
        if last <= first or original[first:last] != block:
            raise ValueError(f"light {name} block changed; review it before any replacement")
        return original[:first] + original[last:] if uninstall else original
    if f"artai-light-{name}:" in original:
        raise ValueError(f"unrecognized light {name} marker; no hook changed")
    if uninstall:
        return original
    # Right after the shebang: the check runs whatever the rest of the hook does, and the
    # rest still reads the same stdin.
    body = original.index("\n") + 1
    return original[:body] + block + original[body:]


def effective_hook(root, name="pre-push"):
    config = subprocess.run(["git", "config", "--path", "--get", "core.hooksPath"],
                            cwd=root, text=True, capture_output=True)
    if config.returncode not in (0, 1):
        raise ValueError("could not read the effective hooks path")
    if config.returncode == 0:
        directory = Path(config.stdout.strip())
        if not directory.is_absolute():
            directory = root / directory
    else:
        directory = Path(subprocess.check_output(
            ["git", "rev-parse", "--path-format=absolute", "--git-path", "hooks"],
            cwd=root, text=True).strip())
    if directory.is_symlink():
        raise ValueError("symlink hooks directory is unsupported; no hook changed")
    return directory / name


def install(path, uninstall=False, apply=False, light=None):
    if light and not path.is_symlink() and not path.exists():
        # Only a light block creates its hook file; the gate block rewrites an existing one.
        if not path.parent.is_dir():
            raise ValueError("hooks directory does not exist; no hook changed")
        before, original_bytes, original = None, b"", None
    else:
        if path.is_symlink() or not path.is_file():
            raise ValueError(f"expected a regular {light} hook" if light else
                             "expected an existing regular pre-push hook")
        before = path.stat()
        original_bytes = path.read_bytes()
        original = original_bytes.decode("utf-8")
    replacement = proposed_light(original, light, uninstall) if light else proposed(original, uninstall)
    if replacement == original:
        print("[hook] unchanged")
        return False
    print("".join(difflib.unified_diff((original or "").splitlines(True), replacement.splitlines(True),
                                     fromfile="/dev/null" if original is None else str(path),
                                     tofile=str(path))), end="")
    if not apply:
        print("[hook] dry-run only; use --apply after compatibility checks")
        return True
    # Atomic replacement leaves an already-running hook on its original inode.
    # The lock serializes this installer; the content check rejects other writers.
    def same_file():
        if before is None:
            return not path.is_symlink() and not path.exists()
        current = path.stat()
        # Reading may update atime; it is not a concurrent content modification.
        fields = ("st_dev", "st_ino", "st_mode", "st_size", "st_mtime_ns", "st_ctime_ns")
        return (not path.is_symlink() and
                all(getattr(current, field) == getattr(before, field) for field in fields) and
                path.read_bytes() == original_bytes)

    with (path.parent / ".artai-verification-install.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if not same_file():
            raise ValueError("hook changed since preview; no hook changed")
        fd, name = tempfile.mkstemp(prefix=f".{path.name}-", dir=path.parent)
        try:
            with os.fdopen(fd, "wb") as stream:
                stream.write(replacement.encode("utf-8"))
                stream.flush()
                os.fsync(stream.fileno())
            os.chmod(name, 0o755 if before is None else stat.S_IMODE(before.st_mode))
            if not same_file():
                raise ValueError("hook changed during preparation; no hook changed")
            if before is None:
                try:
                    os.link(name, path)  # unlike os.replace, never overwrites a hook that appeared meanwhile
                except FileExistsError:
                    raise ValueError("hook changed during preparation; no hook changed") from None
            else:
                os.replace(name, path)
        finally:
            if os.path.exists(name):
                os.unlink(name)
    if light:
        print(f"[hook] removed the light {light} block" if uninstall else f"[hook] installed the light {light} block")
    else:
        print("[hook] installed" if not uninstall else "[hook] restored full checks")
    return True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--apply", action="store_true")
    mode.add_argument("--dry-run", action="store_true", help="default; print the exact diff only")
    parser.add_argument("--uninstall", action="store_true",
                        help="restore the original full gate block; with --light, remove only that light block")
    parser.add_argument("--light", choices=sorted(LIGHT),
                        help="act on this hook's light block instead of the gate block: pre-push runs "
                             "scripts/check-public-tree.sh on every pushed tip, commit-msg runs "
                             "scripts/check-commit-message.py; neither runs the local gates")
    args = parser.parse_args()
    root = Path(subprocess.check_output(["git", "rev-parse", "--show-toplevel"], text=True).strip())
    install(effective_hook(root, args.light or "pre-push"), uninstall=args.uninstall, apply=args.apply,
            light=args.light)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        raise SystemExit(f"[hook] {error}")
