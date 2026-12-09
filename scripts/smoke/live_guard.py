#!/usr/bin/env python3
"""Entry guard for real 3D upstream calls in the smoke scripts (#1004).

AGENTS.md "上游接口与 Fake": 3D has no 2D-style exception. A real 3D call is only allowed on the Issue-declared
path: the gap is written in the Issue's 「真实调用」 section with "是否允许走真实：允许", the register entry still is
`constructed` or `gap` (one API is walked once: an entry that is already `real` is not called again), and the user
agrees to this run. The two live switches (--live, ART_AI_LIVE_ACK=1; upstream_shape.py) do not know any of that, so a
script that can start a real 3D generation also calls this guard before its first request:

  --live-issue N         the Issue (bare number, "#N" allowed, no URL) whose 「真实调用」 section declares the call
                         (or ART_AI_LIVE_ISSUE=N)
  --live-register ID     a register.json entry that call fills (repeatable; or ART_AI_LIVE_REGISTER=ID,ID)

The guard refuses (the script exits 2 with the next step) unless the Issue is given, at least one entry is given, every
entry exists, is a 3D Provider's, is not `real`, and the Issue body has a 「真实调用」 section that answers
"是否允许走真实" with 允许 and names every entry. It reads the Issue with `gh issue view` (read_issue_body); tests
inject a reader, the scripts have no switch around it. 2D generation and chat model calls are not 3D: they never call
this guard (AGENTS.md "真实调用须先问", the dev-test 2D and chat exception), and a fake or mixed target generates 3D on
the fake, so the scripts call it for the live shape only.

What the declaration binds depends on the script. An endpoint-chain script (meshy, tripo, hyper3d) must select its
steps with --only and every selected 3D step's create endpoint (from the Catalog Offering) must be one of the declared,
not yet real entries' endpoints. An Agent-driven script cannot know which Offering the Agent picks, so there the
declaration is a ticket to run, not a bound on the calls: the scope is the declared entries and the operator's own
control (approval mode, the user's consent); the guard only checks that the entries exist, are a 3D Provider's, are not
real and are named by the Issue.

Shell entries call the same checks:

  live_guard.py require [--provider P] [--endpoint "POST /path"] [--step-endpoint STEP:VERSION:"POST /path" ...]
                        [--live-issue N] [--live-register ID ...]
"""
import argparse
import json
import os
import re
import subprocess
import sys

sys.dont_write_bytecode = True

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
DEFAULT_REGISTER = os.path.join(REPO, "internal", "testutil", "fakeupstream", "register", "register.json")
ISSUE_FLAG = "--live-issue"
REGISTER_FLAG = "--live-register"
ISSUE_VARIABLE = "ART_AI_LIVE_ISSUE"
REGISTER_VARIABLE = "ART_AI_LIVE_REGISTER"
SECTION_TITLE = "真实调用"
# The register's providers that generate 3D; the others (2D, matting) are not covered by this guard.
THREE_D_PROVIDERS = ("meshy", "tripo", "hyper3d")
NEXT_STEP = ("next step: declare the call in the Issue's 「真实调用」 section (the gap and its register entry, "
             "\"是否允许走真实：允许\", the API list, the estimated cost, the backfill plan), get the user's consent for "
             "this run, then pass --live-issue N and --live-register ENTRY_ID "
             f"(or {ISSUE_VARIABLE} / {REGISTER_VARIABLE}); AGENTS.md \"上游接口与 Fake\".")
# Only for an Agent-driven script (no Provider, no bound endpoint): an endpoint-bound script does bound its calls.
TICKET_NOTE = (" The declaration is a ticket to run, not a bound on what an Agent-driven script calls: the scope is the "
               "declared entries and your own control")
# The Issue's repository when origin's URL does not name a GitHub one; `gh --repo` also keeps GH_REPO from redirecting it.
REPOSITORY = "LeXwDeX/Plinth"
REMOTE = re.compile(r"github\.com[:/]+([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?/?$")
HEADING = re.compile(r"^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$")
FENCE = re.compile(r"^\s{0,3}(```|~~~)")
ANSWER = re.compile(r"是否允许[^\n：:]*[：:]\s*[*_`\s]*(不允许|允许)([^\n]*)")


class Refusal(Exception):
    """The declaration is missing or does not hold; str() is the message to print (exit code 2)."""


# ------------------------------------------------------------------ arguments

def add_arguments(parser):
    parser.add_argument(ISSUE_FLAG, metavar="N",
                        help="Issue whose 「真实调用」 section declares a real 3D call (also needed with --live on a "
                             f"live target that can start 3D; or {ISSUE_VARIABLE})")
    parser.add_argument(REGISTER_FLAG, action="append", default=[], metavar="ENTRY_ID",
                        help=f"register.json entry the real 3D call fills (repeatable; or {REGISTER_VARIABLE}=ID,ID)")


def declaration_inputs(arguments, environ):
    """(issue ref, [entry ids]) from the parsed arguments, else the environment; the command line wins."""
    issue = getattr(arguments, "live_issue", None) or environ.get(ISSUE_VARIABLE) or ""
    entries = list(getattr(arguments, "live_register", None) or [])
    if not entries:
        entries = [item.strip() for item in (environ.get(REGISTER_VARIABLE) or "").split(",") if item.strip()]
    return str(issue).strip(), entries


def parse_issue_ref(text):
    """The Issue number of "1004" or "#1004"; None when it is not one. A URL is refused on purpose: a bare number
    always means this repository's Issue, a URL could name another repository's."""
    match = re.fullmatch(r"#?(\d+)", (text or "").strip())
    return int(match.group(1)) if match and int(match.group(1)) > 0 else None


# ------------------------------------------------------------------ the Issue and the register

def issue_repository(run=subprocess.run):
    """"owner/name" of the checkout's origin on GitHub, else REPOSITORY."""
    try:
        result = run(["git", "remote", "get-url", "origin"], cwd=REPO, capture_output=True, text=True, timeout=30)
    except (OSError, subprocess.SubprocessError):
        return REPOSITORY
    match = REMOTE.search((result.stdout or "").strip()) if result.returncode == 0 else None
    return match.group(1) if match else REPOSITORY


def read_issue_body(number, run=subprocess.run, repository=None):
    """The Issue body, read with the GitHub CLI from the checkout's repository (an explicit --repo, so GH_REPO cannot
    point it elsewhere); raises Refusal when it cannot be read."""
    repository = repository or issue_repository()
    try:
        result = run(["gh", "issue", "view", str(number), "--repo", repository, "--json", "body", "--jq", ".body"],
                     cwd=REPO, capture_output=True, text=True, timeout=60)
    except (OSError, subprocess.SubprocessError):
        raise Refusal(f"cannot read Issue #{number}: the GitHub CLI (gh) is not usable") from None
    if result.returncode != 0:
        raise Refusal(f"cannot read Issue #{number}: gh issue view failed")
    return result.stdout or ""


def heading_title(text):
    """A heading's title without emphasis, quotes or a trailing note: "**「真实调用」**（声明）" -> "真实调用"."""
    title = re.sub(r"[\s*_`「」『』\"“”]", "", text or "")
    return re.sub(r"[（(][^（()）]*[)）]$", "", title)


def declared_section(body):
    """The text of the Issue's 「真实调用」 section (its heading excluded, up to the next heading of the same or a
    higher level), or None when the body has none. A heading titled exactly 「真实调用」 wins over an earlier one that
    only contains the words (「不涉及真实调用」, 「真实调用门禁说明」); with no exact title, the first that contains them."""
    lines = (body or "").splitlines()
    # A "# ..." line inside a fenced code block (a shell comment) is not a heading: it neither opens nor ends a section.
    matches, fenced = [], False
    for line in lines:
        if FENCE.match(line):
            fenced = not fenced
            matches.append(None)
        else:
            matches.append(None if fenced else HEADING.match(line))
    headings = [(index, match) for index, match in enumerate(matches) if match and SECTION_TITLE in match.group(2)]
    exact = [(index, match) for index, match in headings if heading_title(match.group(2)) == SECTION_TITLE]
    if not headings:
        return None
    index, match = (exact or headings)[0]
    level, start = len(match.group(1)), index + 1
    end = len(lines)
    for index in range(start, len(lines)):
        match = matches[index]
        if match and len(match.group(1)) <= level:
            end = index
            break
    return "\n".join(lines[start:end])


def section_allows(section):
    """The section answers 是否允许走真实 and every answer is 允许 (not written counts as not allowed). An answer line
    that also says 不允许 ("允许/不允许", "允许或不允许": the question left unanswered) is not an answer of 允许."""
    answers = ANSWER.findall(section or "")
    return bool(answers) and all(answer == "允许" and "不允许" not in rest for answer, rest in answers)


def names_entry(section, entry_id):
    """The section names the entry as a whole ID: "tripo-v3/rig-check-pricing" does not name "tripo-v3/rig-check"
    (register IDs are letters, digits, '-' and '/', and some are prefixes of others)."""
    pattern = r"(?<![A-Za-z0-9_/-])" + re.escape(entry_id) + r"(?![A-Za-z0-9_/-])"
    return re.search(pattern, section or "") is not None


def load_register(path):
    """id -> entry of register.json; raises Refusal when it cannot be read."""
    try:
        with open(path, encoding="utf-8") as handle:
            entries = json.load(handle)["entries"]
        return {entry["id"]: entry for entry in entries}
    except (OSError, ValueError, KeyError, TypeError):
        raise Refusal("cannot read the fake register (register.json)") from None


# ------------------------------------------------------------------ the guard

def declared_live_3d_problems(provider, endpoint, issue_ref, entry_ids, register_path=None, read_issue=None,
                              endpoints=()):
    """Why the real 3D call is not declared: a list of problems, empty when it is. `provider` limits the entries
    to that Provider (None: any 3D Provider, for a script whose Agent picks the Offering); `endpoint` ("POST /path"),
    when given, must be one of each entry's endpoints. `endpoints` is a list of (label, api version or None,
"POST /path"): every one must be an endpoint of at least one declared entry (of that api version when given), so the
declaration covers each call the script will send. `read_issue(number)` returns the Issue body."""
    problems = []
    number = parse_issue_ref(issue_ref)
    if number is None:
        hint = " (a bare number such as 1004, not a URL)" if (issue_ref or "").strip() else ""
        problems.append(f"no valid Issue given ({ISSUE_FLAG} N{hint}): a real 3D call must be declared in an Issue")
    if not entry_ids:
        problems.append(f"no register entry given ({REGISTER_FLAG} ENTRY_ID): name the register.json entry the call fills")
    if problems:
        return problems
    register = load_register(register_path or DEFAULT_REGISTER)
    for entry_id in entry_ids:
        entry = register.get(entry_id)
        if entry is None:
            problems.append(f"register entry {entry_id!r} does not exist")
        elif provider is not None and entry.get("provider") != provider:
            problems.append(f"register entry {entry_id!r} belongs to {entry.get('provider')!r}, not {provider!r}")
        elif provider is None and entry.get("provider") not in THREE_D_PROVIDERS:
            problems.append(f"register entry {entry_id!r} is not a 3D Provider's ({', '.join(THREE_D_PROVIDERS)})")
        elif endpoint and endpoint not in (entry.get("endpoints") or []):
            problems.append(f"register entry {entry_id!r} does not list the endpoint {endpoint!r}")
        elif entry.get("status") == "real":
            problems.append(f"register entry {entry_id!r} is already real: one API is walked once; to sample it again "
                            "first set it back to constructed or gap and say why in the Issue")
    if problems:
        return problems
    for label, version, wanted, *owner in endpoints:
        # An optional fourth item names the Provider that sends the call (a script that submits to several
        # Providers): an entry of another Provider that happens to list the same path does not cover it.
        covered = any(wanted in (register[entry_id].get("endpoints") or [])
                      and (not version or str(register[entry_id].get("api") or "").endswith(version))
                      and (not owner or register[entry_id].get("provider") == owner[0])
                      for entry_id in entry_ids)
        if not covered:
            problems.append(f"step {label!r} sends {wanted}{' (' + version + ')' if version else ''}, which none of the "
                            "declared register entries lists")
    if problems:
        return problems
    body = (read_issue or read_issue_body)(number)
    section = declared_section(body)
    if section is None:
        return [f"Issue #{number} has no 「{SECTION_TITLE}」 section, which counts as not allowed"]
    if not section_allows(section):
        problems.append(f"Issue #{number}: its 「{SECTION_TITLE}」 section does not declare \"是否允许走真实：允许\" "
                        "(not written or 不允许 counts as not allowed)")
    for entry_id in entry_ids:
        if not names_entry(section, entry_id):
            problems.append(f"Issue #{number}: its 「{SECTION_TITLE}」 section does not name the register entry {entry_id!r}")
    return problems


def ticket_note(declaration):
    """One line for a script that passed the guard without binding its calls (an Agent-driven script)."""
    return (f"# real 3D declaration: Issue #{declaration['issue']}, " + ", ".join(declaration["register_entries"])
            + "; a ticket to run, not a bound on the calls: the scope is the declared entries and the operator's control")


def refusal_message(problems, agent_driven=False):
    return ("refusing to run: a real 3D call needs a declaration. " + "; ".join(problems) + ". " + NEXT_STEP
            + (TICKET_NOTE if agent_driven else ""))


def require_declared_live_3d(provider, endpoint, issue_ref, entry_ids, register_path=None, read_issue=None,
                             endpoints=()):
    """Return the declaration {"issue", "register_entries"} to record in the evidence, or raise Refusal."""
    try:
        problems = declared_live_3d_problems(provider, endpoint, issue_ref, entry_ids, register_path, read_issue,
                                             endpoints)
    except Refusal as error:
        problems = [str(error)]
    if problems:
        raise Refusal(refusal_message(problems, agent_driven=provider is None and not endpoint and not endpoints))
    return {"issue": parse_issue_ref(issue_ref), "register_entries": list(entry_ids)}


def check_arguments(arguments, environ, provider=None, endpoint=None, register_path=None, read_issue=None,
                    endpoints=()):
    """(declaration, refusal) for a script that is about to start real 3D: the inputs come from its parsed
    arguments and environment. Exactly one of the two is None."""
    issue, entries = declaration_inputs(arguments, environ)
    try:
        return require_declared_live_3d(provider, endpoint, issue, entries, register_path, read_issue, endpoints), None
    except Refusal as error:
        return None, str(error)


def check_argv(argv, environ, provider=None, endpoint=None, endpoints=()):
    """check_arguments for a script that does not parse its command line with argparse (only the two declaration
    options are read from argv, the rest is ignored)."""
    parser = argparse.ArgumentParser(add_help=False, allow_abbrev=False)
    add_arguments(parser)
    arguments, _ = parser.parse_known_args(argv)
    return check_arguments(arguments, environ, provider, endpoint, endpoints=endpoints)


def parse_step_endpoint(text):
    """(step, api version or None, "METHOD /path") of a `STEP:VERSION:METHOD /path` binding (the version may be empty);
    None when it is not one."""
    parts = (text or "").split(":", 2)
    if len(parts) != 3 or not parts[0].strip() or not re.fullmatch(r"[A-Z]+ /\S*", parts[2].strip()):
        return None
    return parts[0].strip(), parts[1].strip() or None, parts[2].strip()


def real_endpoint_notices(provider, endpoints, register_path=None):
    """NOTICE lines for the bound steps whose endpoint (of that api version) also appears in register entries that are
    already `real`: the declared entries are not real (checked above), but AGENTS.md "一个 API 只走一次" counts the
    Offering and parameter shape too, which the register does not record, so the operator checks this call is another
    one (the same advice as the endpoint-chain scripts' notice)."""
    try:
        register = load_register(register_path or DEFAULT_REGISTER)
    except Refusal:
        return []
    notices = []
    for label, version, wanted, *_ in endpoints:
        walked = sorted(key for key, entry in register.items()
                        if entry.get("status") == "real" and (provider is None or entry.get("provider") == provider)
                        and wanted in (entry.get("endpoints") or [])
                        and (not version or str(entry.get("api") or "").endswith(version)))
        if walked:
            shown = ", ".join(walked[:3]) + (f" and {len(walked) - 3} more" if len(walked) > 3 else "")
            notices.append(f"NOTICE: step {label!r} sends {wanted}{' (' + version + ')' if version else ''}, which register "
                           f"entries already real also list ({shown}); one API is walked once, so make sure this "
                           "call is another Offering or parameter shape")
    return notices


# ------------------------------------------------------------------ command line (shell entries)

def main(argv=None, environ=None):
    argv = sys.argv[1:] if argv is None else list(argv)
    environ = os.environ if environ is None else environ
    if not argv or argv[0] != "require":
        print(__doc__, file=sys.stderr)
        return 2
    parser = argparse.ArgumentParser(prog="live_guard.py require", allow_abbrev=False)
    parser.add_argument("--provider")
    parser.add_argument("--endpoint")
    parser.add_argument("--step-endpoint", action="append", default=[], metavar="STEP:VERSION:'POST /path'",
                        help="a step the caller will send and the endpoint (and api version, may be empty) it uses; "
                             "repeatable: each must be listed by a declared entry (#1020)")
    add_arguments(parser)
    arguments, _ = parser.parse_known_args(argv[1:])  # the calling script's own options (--live ...) are not ours
    bindings = []
    for text in arguments.step_endpoint:
        binding = parse_step_endpoint(text)
        if binding is None:
            print(f"refusing to run: --step-endpoint {text!r} is not STEP:VERSION:'METHOD /path'", file=sys.stderr)
            return 2
        bindings.append(binding)
    declaration, refusal = check_arguments(arguments, environ, arguments.provider, arguments.endpoint, endpoints=bindings)
    if refusal:
        print(refusal, file=sys.stderr)
        return 2
    print(f"declared in Issue #{declaration['issue']}: " + ", ".join(declaration["register_entries"]))
    if bindings:
        for notice in real_endpoint_notices(arguments.provider, bindings):
            print(notice, file=sys.stderr)
    elif arguments.provider is None and not arguments.endpoint:
        # Only an Agent-driven caller (no Provider, nothing bound) gets the "ticket to run" note, as refusal_message.
        print(ticket_note(declaration), file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
