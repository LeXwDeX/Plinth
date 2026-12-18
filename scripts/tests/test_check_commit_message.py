"""Rules of scripts/check-commit-message.py (#1232): the Issue trailer and closing keywords."""
import importlib.util
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).parents[1] / "check-commit-message.py"
SPEC = importlib.util.spec_from_file_location("check_commit_message", SCRIPT)
check = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(check)

KEYWORDS = ("close", "closes", "closed", "fix", "fixes", "fixed", "resolve", "resolves", "resolved")
REFERENCES = ("#12", "GH-12", "owner/repo#12", "https://github.com/owner/repo/issues/12",
              "https://github.com/owner/repo/pull/12")
TRAILER = "Issue: #1232"
NO_TRAILER = 'no "Issue: #N" trailer at the end; add a last line "Issue: #N" with the issue number'
# What git commit -v leaves below the message: template comments, the scissors line, the diff.
VERBOSE_TAIL = (
    "# Please enter the commit message for your changes. Lines starting\n"
    "# with '#' will be ignored, and an empty message aborts the commit.\n"
    "#\n"
    "# On branch agent/1232-light-hooks\n"
    "# Changes to be committed:\n"
    "#\tmodified:   notes.md\n"
    "#\n"
    "# ------------------------ >8 ------------------------\n"
    "# Do not modify or remove the line above.\n"
    "# Everything below it will be ignored.\n"
    "diff --git a/notes.md b/notes.md\n"
    "--- a/notes.md\n"
    "+++ b/notes.md\n"
    "@@ -1 +1,3 @@\n"
    " notes\n"
    "+Fixes #12\n"
    "+Issue: #9\n")


def message(*paragraphs, trailer=TRAILER):
    """Paragraphs joined by blank lines; the Issue trailer comes last unless trailer is None."""
    return "\n\n".join([*paragraphs] + ([trailer] if trailer else [])) + "\n"


class TrailerTests(unittest.TestCase):
    def test_message_without_the_trailer_is_rejected(self):
        missing = {
            "subject only": "feat(scripts): add a light hook\n",
            "body, no trailer": message("feat: add a hook", "A body paragraph.", trailer=None),
            "only a Refs line": message("feat: add a hook", "Refs #12", trailer=None),
            "no hash": message("feat: add a hook", trailer="Issue: 12"),
            "no colon": message("feat: add a hook", trailer="Issue #12"),
            "no space": message("feat: add a hook", trailer="Issue:#12"),
            "lower case key": message("feat: add a hook", trailer="issue: #12"),
            "issue zero": message("feat: add a hook", trailer="Issue: #0"),
            "text after the number": message("feat: add a hook", trailer="Issue: #12 and #13"),
            "indented": message("feat: add a hook", trailer="  Issue: #12"),
            "inside a sentence": message("feat: add a hook", trailer="See Issue: #12"),
            "followed by prose": message("feat: add a hook", "Issue: #12", "One more paragraph.", trailer=None),
            "as the subject": "Issue: #12\n",
            "only in a comment line": "feat: add a hook\n\n# Issue: #12\n",
        }
        for name, text in missing.items():
            with self.subTest(name):
                self.assertEqual(check.problems(text), [NO_TRAILER])

    def test_message_with_the_trailer_is_accepted(self):
        accepted = {
            "subject and trailer": message("feat(scripts): add a light hook"),
            "body, Refs, trailer": message("feat: add a hook", "A body paragraph.", "Refs #12"),
            "no blank line before": "feat: add a hook\nIssue: #12\n",
            "no final newline": "feat: add a hook\n\nIssue: #12",
            "trailing blank lines and spaces": "feat: add a hook\n\nIssue: #12  \n\n\n",
            "CRLF": "feat: add a hook\r\n\r\nIssue: #12\r\n",
            "another trailer after": message(
                "feat: add a hook", trailer="Issue: #12\nCo-Authored-By: A B <a@example.invalid>"),
            "another trailer after a blank line": message(
                "feat: add a hook", "Issue: #12", trailer="Signed-off-by: A B <a@example.invalid>"),
            "two issues": message("feat: add a hook", trailer="Issue: #12\nIssue: #13"),
            "cherry-pick -x line after": message(
                "feat: add a hook", trailer="Issue: #12\n(cherry picked from commit 0123abcd)"),
            "non-ASCII text": message("docs(regression): 回填回归行", "正文一段。"),
        }
        for name, text in accepted.items():
            with self.subTest(name):
                self.assertEqual(check.problems(text), [])


class ClosingKeywordTests(unittest.TestCase):
    def test_every_keyword_with_every_reference_form_is_rejected(self):
        for keyword in KEYWORDS:
            for spelling in (keyword, keyword.capitalize(), keyword.upper()):
                for colon in ("", ":"):
                    for reference in REFERENCES:
                        phrase = f"{spelling}{colon} {reference}"
                        with self.subTest(phrase):
                            self.assertEqual(check.problems(message("feat: add a hook", phrase)), [
                                f'closing keyword "{phrase}" closes that issue on merge; '
                                f'write "Refs {reference}" or keep the reference away from the keyword'])

    def test_keyword_is_found_wherever_it_stands(self):
        placed = {
            "in the subject": (message("feat: add a hook, fixes #12"), "fixes #12"),
            "mid sentence": (message("feat: add a hook", "This change fixes #12 and tidies the docs."), "fixes #12"),
            "after CJK punctuation": (message("feat: add a hook", "说明：Closes #12。"), "Closes #12"),
            "in brackets": (message("feat: add a hook", "Cleanup (resolves #12)."), "resolves #12"),
            "after a hyphen": (message("feat: add a hook", "A bug-fix #12 note."), "fix #12"),
            "tab after the colon": (message("feat: add a hook", "Fixes:\t#12"), "Fixes:\t#12"),
            "several spaces": (message("feat: add a hook", "closed   #12"), "closed   #12"),
            # GitHub links GH-N like #N; the form exists for messages where "#" starts a comment.
            "lower-case GH- reference": (message("feat: add a hook", "closes gh-12"), "closes gh-12"),
            # GitHub reads this Conventional Commits subject as the keyword.
            "subject that starts with the issue": (message("fix: #12 the hook keeps stdin"), "fix: #12"),
            "revert of such a subject": (message('Revert "fix: #12 the hook"', "This reverts commit 0123abcd."),
                                         "fix: #12"),
        }
        for name, (text, phrase) in placed.items():
            with self.subTest(name):
                found = check.problems(text)
                self.assertEqual(len(found), 1, found)
                self.assertTrue(found[0].startswith(f'closing keyword "{phrase}" closes that issue on merge; '), found)

    def test_each_distinct_phrase_is_reported_once(self):
        found = check.problems(message("feat: add a hook", "Fixes #12, fixes #13.", "Fixes #12 again."))
        self.assertEqual([reason.split('"')[1] for reason in found], ["Fixes #12", "fixes #13"])

    def test_missing_trailer_and_keyword_are_both_reported(self):
        found = check.problems("feat: add a hook\n\nCloses #12\n")
        self.assertEqual(len(found), 2, found)
        self.assertEqual(found[0], NO_TRAILER)
        self.assertTrue(found[1].startswith('closing keyword "Closes #12"'), found)

    def test_conventional_prefixes_and_ordinary_words_are_not_rejected(self):
        fine = [
            "fix: 修复钩子安装脚本",
            "fix(scripts): repair the hook installer",
            "fix(scripts): #12 handling of deleted refs",
            "fix!: drop the old flag",
            "docs: explain how to fix the hook",
            "feat: fixes for the installer (#1226)",
            "feat: follow-up fixes, see #12",
            "refactor: the fix in #12 was incomplete",
            "feat: fix the bug that #12 describes",
            "feat: fixes issue #12 in passing",
            "feat: hotfix #12",
            "feat: prefix #12",
            "feat: unresolved #12 stays open",
            "feat: enclosed #12",
            "feat: fixed 12 tests",
            "feat: closes the gap",
            "feat: resolve https://example.invalid/owner/repo/issues/12",
            "feat: close https://github.com/owner/repo/tree/12",
            "feat: fix #abc",
            "feat: fix GH-abc",
            "feat: fixes GH actions cache key 12",
            "feat: Refs #12",
        ]
        for text in fine:
            with self.subTest(text):
                self.assertEqual(check.problems(message(text)), [])
                self.assertEqual(check.problems(message("feat: add a hook", text)), [])


class CleanupTests(unittest.TestCase):
    def test_comment_lines_and_the_verbose_diff_are_not_judged(self):
        # The diff holds a trailer-looking line and a closing keyword; neither counts.
        self.assertEqual(check.judged_lines(message("feat: add a hook") + VERBOSE_TAIL),
                         ["feat: add a hook", "", TRAILER])
        self.assertEqual(check.problems(message("feat: add a hook") + VERBOSE_TAIL), [])
        self.assertEqual(check.problems("feat: add a hook\n\nBody.\n" + VERBOSE_TAIL), [NO_TRAILER])

    def test_closing_keyword_in_a_comment_line_is_rejected(self):
        # git commit -m/-F (cleanup whitespace) keeps "#" lines in the commit.
        for text in (message("feat: add a hook") + "# Fixes #12\n",
                     "feat: add a hook\n\n# Fixes #12\n\n" + TRAILER + "\n"):
            with self.subTest(text):
                found = check.problems(text)
                self.assertEqual(len(found), 1, found)
                self.assertTrue(found[0].startswith('closing keyword "Fixes #12"'), found)

    def test_rebase_status_todo_lines_are_not_searched(self):
        # Rewording the offending commit itself: git's status comment repeats its old subject.
        status = ("# interactive rebase in progress; onto 6220d6b\n"
                  "# Last command done (1 command done):\n"
                  "#    reword 1a2d040 # fix: #12 picked from elsewhere\n"
                  "# Next commands to do (2 remaining commands):\n"
                  "#    pick fe0715c Closes #13\n"
                  "#    fixup -C 0e01eba # resolves #14\n"
                  "#    merge -C 171bfec topic # Fixes #15\n")
        self.assertEqual(check.problems(message("fix: picked from elsewhere (Refs #12)") + status), [])
        self.assertEqual(check.problems(message("feat: b") + status, "auto"), [])
        # Other comment lines are still searched.
        found = check.problems(message("feat: b") + status + "# Fixes #12\n")
        self.assertEqual(len(found), 1, found)
        self.assertTrue(found[0].startswith('closing keyword "Fixes #12"'), found)

    def test_the_same_tail_is_rejected_once_it_counts(self):
        # Guards the test above: without a scissors line the tail does break both rules.
        tail = VERBOSE_TAIL.replace("# ---", "; ---")
        found = check.problems(message("feat: add a hook") + tail)
        self.assertEqual(len(found), 2, found)
        self.assertEqual(found[0], NO_TRAILER)
        self.assertTrue(found[1].startswith('closing keyword "Fixes #12"'), found)

    def test_text_below_a_scissors_line_typed_with_m_is_searched(self):
        # git commit -m/-F keeps the scissors line and what follows it in the commit.
        scissors = "# ------------------------ >8 ------------------------\n"
        for tail in ("Fixes #13\n", "# Fixes #13\n",
                     "# Do not modify or remove the line above.\nFixes #13\ndiff --git a/x b/x\n",
                     "Notes.\ndiff --git a/x b/x\n+Fixes #13\n"):
            with self.subTest(tail):
                found = check.problems(message("feat: add a hook") + scissors + tail)
                self.assertEqual(len(found), 1, found)
                self.assertTrue(found[0].startswith('closing keyword "'), found)
                self.assertIn("#13", found[0])
        # The trailer is still judged above the scissors line.
        self.assertEqual(check.problems(message("feat: add a hook") + scissors + "Notes.\n"), [])

    def test_verbose_diff_after_a_localized_note_is_skipped(self):
        # git words its note in the user's language; only the layout counts: comments, then the diff.
        tail = VERBOSE_TAIL.replace("# Do not modify or remove the line above.\n# Everything below it will be ignored.\n",
                                    "# 不要改动或删除上面的一行。\n# 其下所有内容都将被忽略。\n")
        self.assertEqual(check.problems(message("feat: add a hook") + tail), [])
        self.assertEqual(check.below_scissors(message("feat: add a hook") + tail),
                         ["# 不要改动或删除上面的一行。", "# 其下所有内容都将被忽略。"])

    def test_only_comments_is_an_empty_message(self):
        for text in ("", "\n\n", "# Please enter the commit message\n#\n", VERBOSE_TAIL):
            with self.subTest(text[:20]):
                self.assertEqual(check.problems(text), [])

    def test_auto_comment_prefix_tries_each_prefix_git_may_pick(self):
        # A "#tag" line made git pick ";"; the template comments and the verbose diff use it.
        text = ("feat: add a hook\n\n#tag\n\nIssue: #5\n; Please enter the commit message\n"
                "; ------------------------ >8 ------------------------\ndiff --git a/x b/x\n+Fixes #9\n")
        self.assertEqual(len(check.problems(text)), 2)
        self.assertEqual(check.problems(text, "auto"), [])
        self.assertEqual(check.problems(message("feat: add a hook") + "# a comment\n", "auto"), [])
        # No prefix hides a missing trailer or a closing keyword in the message itself.
        self.assertEqual(check.problems("feat: add a hook\n", "auto"), [NO_TRAILER])
        found = check.problems(message("feat: add a hook", "Fixes #12"), "auto")
        self.assertEqual(len(found), 1, found)
        self.assertTrue(found[0].startswith('closing keyword "Fixes #12"'), found)

    def test_other_comment_prefix(self):
        text = ("feat: add a hook\n\n#12 is the tracking issue.\n\nIssue: #12\n; a comment\n"
                "; ------------------------ >8 ------------------------\ndiff --git a/x b/x\n+Closes #13\n")
        self.assertEqual(check.judged_lines(text, ";"),
                         ["feat: add a hook", "", "#12 is the tracking issue.", "", "Issue: #12"])
        self.assertEqual(check.problems(text, ";"), [])
        # Under the default prefix the ";" lines and the diff are message text.
        self.assertEqual(len(check.problems(text)), 2)


class LetThroughTests(unittest.TestCase):
    def test_merge_and_autosquash_messages_are_not_judged(self):
        let_through = [
            "Merge branch 'main' into agent/1232-light-hooks\n",
            "Merge pull request #1226 from owner/agent/1225-hook\n\nfix(scripts): repair the installer\n",
            "Merge remote-tracking branch 'origin/main'\n\n# Conflicts:\n#\tdev_test.md\n",
            "Merge tag 'v1.9.14'\n",
            "fixup! feat: add a hook\n",
            "fixup! fix: #12 take the hook out\n",
            "fixup! feat: add a hook\n\nnotes autosquash drops, see #12\n",
            "# a comment first\n\nfixup! feat: add a hook\n",
            "amend! feat: add a hook\n\nMerge branch 'topic'\n",
        ]
        for text in let_through:
            with self.subTest(text.splitlines()[0]):
                self.assertEqual(check.problems(text), [])

    def test_merge_and_fixup_still_may_not_hold_a_closing_keyword(self):
        # Merged into the default branch as is, or left unsquashed, such a line closes the issue.
        for text in ("Merge branch 'topic'\n\nCloses #12\n",
                     "fixup! feat: add a hook\n\nnotes autosquash drops, fixes #12\n",
                     "amend! feat: add a hook\n\nMerge branch 'topic'\n\nFixes #12\n"):
            with self.subTest(text.splitlines()[0]):
                found = check.problems(text)
                self.assertEqual(len(found), 1, found)
                self.assertIn("closing keyword", found[0])

    def test_amend_body_is_judged_as_the_message_that_replaces_the_target(self):
        # git rebase --autosquash keeps this body and does not run commit-msg again.
        subject = "amend! feat: add a hook\n\n"
        self.assertEqual(check.problems(subject + "feat: add a better hook\n\n" + TRAILER + "\n"), [])
        self.assertEqual(check.problems(subject + "amend! feat: add a hook\n\nfeat: better\n\n" + TRAILER + "\n"), [])
        self.assertEqual(check.problems(subject + "feat: add a better hook\n"), [NO_TRAILER])
        self.assertEqual(check.problems(subject + TRAILER + "\n"), [NO_TRAILER])
        found = check.problems(subject + "feat: add a better hook\n\nFixes #12\n\n" + TRAILER + "\n")
        self.assertEqual(len(found), 1)
        self.assertIn('closing keyword "Fixes #12"', found[0])
        # No body: git aborts that commit itself.
        self.assertEqual(check.problems("amend! feat: add a hook\n"), [])

    def test_squash_body_may_not_hold_a_closing_keyword(self):
        # Autosquash appends this body to the target's message, which has the trailer.
        for text in ("squash! feat: add a hook\n", "squash! feat: add a hook\n\nextra notes for #12\n",
                     "squash! fix: #12 take the hook out\n\nextra notes\n"):
            with self.subTest(text):
                self.assertEqual(check.problems(text), [])
        found = check.problems("squash! feat: add a hook\n\nextra notes, fixes #12\n")
        self.assertEqual(len(found), 1)
        self.assertIn('closing keyword "fixes #12"', found[0])

    def test_revert_and_lookalike_subjects_are_ordinary_commits(self):
        ordinary = [
            'Revert "feat: add a hook"\n\nThis reverts commit 0123abcd.\n',
            "merge: 回填回归验证（#2 #941）\n",
            "Merged two helpers into one\n",
            "Fixup! feat: add a hook\n",
            "fixup!feat: add a hook\n",
            "feat: fixup! is not a prefix here\n",
        ]
        for text in ordinary:
            with self.subTest(text.splitlines()[0]):
                self.assertEqual(check.problems(text), [NO_TRAILER])
                self.assertEqual(check.problems(text + "\n" + TRAILER + "\n"), [])


class CommandLineTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        # No inherited GIT_* (this suite also runs inside a pre-push hook), no user or system configuration.
        self.env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}
        self.env.pop("XDG_CONFIG_HOME", None)
        self.env.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1", HOME=str(self.root))

    def run_check(self, text, cwd=None):
        path = self.root / "COMMIT_EDITMSG"
        path.write_bytes(text if isinstance(text, bytes) else text.encode("utf-8"))
        return subprocess.run([sys.executable, str(SCRIPT), str(path)], cwd=cwd or self.root, env=self.env,
                              capture_output=True, text=True)

    def test_accepted_message_exits_zero_and_prints_nothing(self):
        for text in (message("feat: add a hook"), b"feat: add a hook\n\n\xff\xfe\n\nIssue: #12\n",
                     "Merge branch 'topic'\n"):
            with self.subTest(text[:24]):
                result = self.run_check(text)
                self.assertEqual((result.returncode, result.stdout, result.stderr), (0, "", ""))

    def test_rejection_exits_one_with_one_line_per_reason(self):
        result = self.run_check("feat: add a hook\n")
        self.assertEqual((result.returncode, result.stdout), (1, ""))
        self.assertEqual(result.stderr, "[commit-msg] rejected: " + NO_TRAILER + "\n")
        result = self.run_check("feat: add a hook\n\nResolves owner/repo#12\n")
        self.assertEqual(result.returncode, 1)
        self.assertEqual(result.stderr.splitlines(), [
            "[commit-msg] rejected: " + NO_TRAILER,
            '[commit-msg] rejected: closing keyword "Resolves owner/repo#12" closes that issue on merge; '
            'write "Refs owner/repo#12" or keep the reference away from the keyword'])

    def test_usage_error_and_unreadable_file_exit_two(self):
        for argv in ([], ["one", "two"], [str(self.root / "missing")]):
            with self.subTest(argv=len(argv)):
                result = subprocess.run([sys.executable, str(SCRIPT), *argv], cwd=self.root, env=self.env,
                                        capture_output=True, text=True)
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertEqual(len(result.stderr.splitlines()), 1, result.stderr)

    def test_comment_prefix_follows_the_repository_configuration(self):
        repo = self.root / "repo"
        subprocess.run(["git", "init", "-q", str(repo)], check=True, env=self.env)
        # Each text is accepted only when its trailing comment line is dropped.
        semicolon = "feat: add a hook\n\n#12 is the tracking issue.\n\nIssue: #12\n; a comment\n"
        number_sign = "feat: add a hook\n\nIssue: #12\n# a comment\n"
        self.assertEqual([self.run_check(text, repo).returncode for text in (number_sign, semicolon)], [0, 1])
        for key, value, accepted, rejected in (("core.commentChar", ";", semicolon, number_sign),
                                               ("core.commentString", ";", semicolon, number_sign)):
            with self.subTest(key=key, value=value):
                subprocess.run(["git", "-C", str(repo), "config", key, value], check=True, env=self.env)
                self.assertEqual([self.run_check(text, repo).returncode for text in (accepted, rejected)], [0, 1])
                subprocess.run(["git", "-C", str(repo), "config", "--unset", key], check=True, env=self.env)
        # "auto": either prefix may be the one git picked.
        subprocess.run(["git", "-C", str(repo), "config", "core.commentChar", "auto"], check=True, env=self.env)
        self.assertEqual([self.run_check(text, repo).returncode for text in (number_sign, semicolon)], [0, 0])
        self.assertEqual(self.run_check("feat: add a hook\n", repo).returncode, 1)


if __name__ == "__main__":
    unittest.main()
