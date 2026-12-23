"""Runs scripts/smoke/test-release-rollback.sh in the "scripts tests" gate (#1281).

Nothing ran that file, so it stayed broken after release-server-steps.sh gained the DEBUG log check. It is offline:
docker and curl are stubs and every release root is a temporary directory.
"""
import os
from pathlib import Path
import signal
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).parents[1] / "smoke" / "test-release-rollback.sh"
TIMEOUT_SECONDS = 600


class ReleaseRollbackTest(unittest.TestCase):
    def test_every_fault_injection_case_passes(self):
        # Only these variables: a GO_* or RELEASE_* setting of the caller would redirect the release script.
        env = {name: os.environ[name] for name in ("PATH", "HOME", "LANG") if name in os.environ}
        with tempfile.TemporaryDirectory() as directory:
            env.update(TMPDIR=directory, PYTHONDONTWRITEBYTECODE="1")
            # A session of its own, so a timeout also stops the parallel workers.
            process = subprocess.Popen(["bash", str(SCRIPT)], env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                       stderr=subprocess.STDOUT, text=True, start_new_session=True)
            try:
                output, _ = process.communicate(timeout=TIMEOUT_SECONDS)
            except subprocess.TimeoutExpired:
                os.killpg(process.pid, signal.SIGKILL)
                output, _ = process.communicate()
                self.fail(f"no result after {TIMEOUT_SECONDS} seconds:\n{output}")
        self.assertEqual(process.returncode, 0, output)
        self.assertEqual(output.splitlines()[-1], "release rollback fault injection passed", output)


if __name__ == "__main__":
    unittest.main()
