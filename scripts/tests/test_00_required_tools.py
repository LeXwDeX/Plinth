"""Preflight for the scripts tests (#685, #746): name a missing command-line tool up front.

`unittest discover` loads modules in sorted order, so this case runs first. Without it a
runner lacking the sqlite3 command line reports dozens of unrelated `FileNotFoundError:
'sqlite3'` errors deep inside the cutover tests, and a missing jq only shows up as skips.
The missing tools fail this one case with a single clear message; nothing is skipped or
relaxed, and the other tests still run and fail as before.
"""
import importlib.util
from pathlib import Path
import shutil
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location('verify_local', Path(__file__).parents[1] / 'verify-local.py')
verify_local = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(verify_local)

# The command-line tools these tests call directly: sqlite3 (cutover source snapshot,
# migration artifacts), jq (the real ETL gate), git and bash (fixtures and shell helpers).
SCRIPTS_TEST_TOOLS = ['git', 'bash', 'jq', 'sqlite3']


def require_scripts_test_tools(case):
    missing = [name for name in SCRIPTS_TEST_TOOLS if shutil.which(name) is None]
    if missing:
        case.fail('missing required tools: ' + ', '.join(missing)
                  + '; the scripts tests call them directly, so later errors such as '
                  "FileNotFoundError: 'sqlite3' come from this; install them on this runner or host first "
                  '(see CONTRIBUTING.md "Development setup")')


class RequiredToolsPreflight(unittest.TestCase):
    def test_the_scripts_tests_tools_are_part_of_the_local_gate_list(self):
        # One list of truth: verify-local.py checks the same tools before any gate runs.
        self.assertEqual([name for name in SCRIPTS_TEST_TOOLS if name not in verify_local.REQUIRED_TOOLS], [])

    def test_the_command_line_tools_the_scripts_tests_call_are_installed(self):
        require_scripts_test_tools(self)

    def test_a_missing_tool_is_named_in_one_clear_failure(self):
        absent = {'sqlite3', 'jq'}
        with patch.object(shutil, 'which', lambda name: None if name in absent else f'/usr/bin/{name}'):
            with self.assertRaisesRegex(AssertionError, r'^missing required tools: jq, sqlite3; .*Development setup'):
                require_scripts_test_tools(self)


if __name__ == '__main__':
    unittest.main()
