#!/usr/bin/env python3
"""Check one commit message: an `Issue: #N` trailer at the end and no closing keyword.

  check-commit-message.py MESSAGE_FILE

Called by the light commit-msg hook block
(scripts/install-local-verification-hook.py --light commit-msg); the rules are
docs/git-delivery.md「提交与推送」.

Judged text: the trailer is judged above the scissors line only. Closing keywords are
also searched below it, because git keeps that text in the commit when the message is
given with -m or -F (default cleanup, also with commit.cleanup=scissors); only the diff
`git commit -v` appends is skipped, recognised by its layout: the scissors line, then
only comment lines (git's note not to touch the line above, in the user's language),
then a line starting with "diff --git ". `git commit -v -m` does drop the text below
the scissors line, but the hook cannot tell it from -m alone, so a closing keyword there
is rejected too. The todo lines of git's rebase status comment
(done and next commands, with the old subjects) are skipped too. The comment prefix is this repository's
core.commentString / core.commentChar, "#" when unset. Comment lines do not count for
the trailer, but they are searched for closing keywords too: a message given with -m
or -F, or kept with --cleanup=whitespace|verbatim, keeps them in the commit. With
"auto" git picks the prefix from the message it prepared, which this hook cannot see,
so each prefix git may pick is tried and the message passes when one of them passes.

No trailer needed, closing keywords still searched:
  * an empty message (git aborts that commit itself);
  * a merge message (the subject starts with "Merge ");
  * a fixup! commit (autosquash drops its message; only the text below its subject
    is searched, since the subject repeats the target's).
Judged by the text autosquash keeps, because git rebase does not run this hook on
the commit it folds that text into:
  * an amend! commit: the text below its subject replaces the target's message, so
    it is judged as a whole message (trailer and closing keywords);
  * a squash! commit: the text below its subject is appended to the target's
    message, so it may hold no closing keyword; it needs no trailer of its own.
A revert is an ordinary commit and needs the trailer.

Reach: git runs the commit-msg hook for git commit (also --amend), git merge and
the reword step of an interactive rebase. git revert, git cherry-pick and the
commits a rebase picks or folds do not run it, so their messages never get here;
amending such a commit does.

Rejected, one line per reason on stderr:
  * no trailer: a line that is exactly `Issue: #N` must follow the subject, and only
    blank lines, other `Key: value` trailers or the line `git cherry-pick -x` appends
    may come after it;
  * a GitHub closing keyword (close, closes, closed, fix, fixes, fixed, resolve,
    resolves, resolved; any case; optional colon) followed by `#N`, `GH-N`,
    `owner/repo#N` or an issue or pull request URL: merged into the default branch
    it closes that issue. The Conventional Commits prefixes `fix:` and
    `fix(scope):` are fine, but a subject written as `fix: #N ...` is rejected
    because GitHub reads it as the keyword.

Exit 0 accepted, 1 rejected, 2 usage or unreadable file.
"""
import re
import subprocess
import sys

SCISSORS = " ------------------------ >8 ------------------------"
# core.commentChar=auto: git uses the first of these that starts no line of the message it prepared.
AUTO_COMMENTS = tuple("#;@!$%^&|:")
ISSUE_TRAILER = re.compile(r"Issue: #[1-9][0-9]*")
ANY_TRAILER = re.compile(r"[A-Za-z0-9-]+: \S.*|\(cherry picked from commit [0-9a-f]+\)")
# The rebase status git puts in the template while a rebase is in progress lists the done and next
# todo lines, with the subjects of the commits as they are now ("#    reword 1a2d040 # fix: #12 x"):
# never part of the message, and rewording that very commit must not be blocked by its old subject.
REBASE_TODO = re.compile(r"\s+(?:p|pick|r|reword|e|edit|s|squash|f|fixup|d|drop|m|merge)"
                         r"(?:\s+-[cC])?\s+[0-9a-f]{4,}\b")
# A keyword glued to a longer word ("prefix", "hotfix") is not one; the reference is group 1.
CLOSING = re.compile(
    r"(?<![A-Za-z0-9_])(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?):?[ \t]+"
    r"(#[0-9]+|GH-[0-9]+|[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[0-9]+"
    r"|https?://(?:www\.)?github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/(?:issues|pull)/[0-9]+)",
    re.IGNORECASE)


def above_scissors(text, comment="#"):
    """The lines above the scissors line, trailing spaces removed."""
    lines = []
    for line in text.splitlines():
        line = line.rstrip()
        if line == comment + SCISSORS:
            break
        lines.append(line)
    return lines


def below_scissors(text, comment="#"):
    """The lines below the first scissors line, trailing spaces removed, without the diff git commit -v appends."""
    lines = [line.rstrip() for line in text.splitlines()]
    try:
        lines = lines[lines.index(comment + SCISSORS) + 1:]
    except ValueError:
        return []
    for index, line in enumerate(lines):
        if not line.startswith(comment):
            return lines[:index] if line.startswith("diff --git ") else lines
    return lines


def judged_lines(text, comment="#"):
    """The lines that count: no comment lines, nothing from the scissors line on, no outer blank lines."""
    lines = [line for line in above_scissors(text, comment) if not line.startswith(comment)]
    while lines and not lines[-1]:
        lines.pop()
    while lines and not lines[0]:
        del lines[0]
    return lines


def below_subject(lines):
    """The judged lines under the first one, without leading blank lines."""
    lines = lines[1:]
    while lines and not lines[0]:
        del lines[0]
    return lines


def problems(text, comment="#"):
    """Reasons to reject this message; empty when it is accepted.

    comment "auto" tries every prefix git may pick and keeps the shortest list of reasons."""
    return min((problems_for(text, prefix) for prefix in (AUTO_COMMENTS if comment == "auto" else (comment,))),
               key=len)


def problems_for(text, comment):
    """Reasons to reject this message under one comment prefix."""
    lines = judged_lines(text, comment)
    comments = [line for line in above_scissors(text, comment)
                if line.startswith(comment) and not REBASE_TODO.match(line[len(comment):])]
    comments += [line for line in below_scissors(text, comment)
                 if not (line.startswith(comment) and REBASE_TODO.match(line[len(comment):]))]
    # Autosquash keeps the text below an amend! or squash! subject, and git rebase does
    # not run this hook on the commit it folds that text into: judge it here.
    while lines and lines[0].startswith("amend! "):
        lines = below_subject(lines)
    found = []
    if lines and lines[0].startswith(("squash! ", "fixup! ")):
        lines = below_subject(lines)
    elif lines and not lines[0].startswith("Merge "):
        last = max((index for index, line in enumerate(lines) if index and ISSUE_TRAILER.fullmatch(line)),
                   default=None)
        if last is None or not all(not line or ANY_TRAILER.fullmatch(line) for line in lines[last + 1:]):
            found.append('no "Issue: #N" trailer at the end; add a last line "Issue: #N" with the issue number')
    seen = set()
    for match in CLOSING.finditer("\n".join(lines + comments)):
        if match.group(0) not in seen:
            seen.add(match.group(0))
            found.append(f'closing keyword "{match.group(0)}" closes that issue on merge; '
                         f'write "Refs {match.group(1)}" or keep the reference away from the keyword')
    return found


def comment_prefix():
    """core.commentString / core.commentChar of this repository: "#" when unset or unreadable, else the value ("auto" too)."""
    try:
        listed = subprocess.run(["git", "config", "--get-regexp", r"^core\.comment(char|string)$"],
                                capture_output=True, text=True, timeout=10, check=False).stdout
    except (OSError, subprocess.SubprocessError):
        return "#"
    values = [line.partition(" ")[2] for line in listed.splitlines()]
    return values[-1] if values and values[-1] else "#"


def main(argv):
    if len(argv) != 1:
        print("usage: check-commit-message.py MESSAGE_FILE", file=sys.stderr)
        return 2
    try:
        with open(argv[0], "rb") as stream:
            text = stream.read().decode("utf-8", "replace")
    except OSError as error:
        print(f"[commit-msg] cannot read the message file: {error}", file=sys.stderr)
        return 2
    found = problems(text, comment_prefix())
    for reason in found:
        print(f"[commit-msg] rejected: {reason}", file=sys.stderr)
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
