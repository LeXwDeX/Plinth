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

A step can also send a paid call the service adds on its own: a Tripo generation Offering that exports formats makes
the service send POST /models/convert after the create call (the Offering's provider_options.convert_endpoint). Such an
accompanying endpoint is bound with the step (accompanying=): a declared, not yet real entry lists it, or register
entries that are already `real` list it (then the run only prints a NOTICE: the register cannot say which Offering made
them real); an endpoint no entry lists at all is refused. Shell entries that choose the model at run time (the L2 probe)
pass --offering ID, which reads the create endpoint, the api version and the accompanying endpoint from the Catalog
(#1022).

Shell entries call the same checks:

  live_guard.py require [--provider P] [--endpoint "POST /path"] [--step-endpoint STEP:VERSION:"POST /path" ...]
                        [--offering OFFERING_ID ...] [--live-issue N] [--live-register ID ...] [--register PATH]

--register PATH (#1032) reads the register entries from PATH instead of the repository's register.json. It is only for
tests that must not depend on the statuses of the real entries (an entry turns `real` once its call is backfilled, and
a case written against it then stops testing what it was written for): they write a synthetic register.json and hand
it to the guard subprocess. It changes where the entries are read, not a single rule, and a run that used it prints a
line saying so; the scripts do not offer it (smoke-l2-livemodel.sh, which forwards its own arguments here, refuses it),
it is refused whenever ART_AI_LIVE_ACK is set (the live switch of a real run), and the default stays the repository's
register.json.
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
CATALOG_PATH = "internal/catalog/default_catalog.json"
# Capabilities of the 2D picture steps of the 3D Providers: the 2D exception of AGENTS.md "真实调用须先问", no declaration.
TWO_D_CAPABILITIES = ("text-to-image", "image-to-image")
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
        raise Refusal(f"cannot read the fake register ({path})") from None


# ------------------------------------------------------------------ the Catalog

_CATALOG = []


def catalog_offerings():
    """id -> Offering of the checkout's default Catalog (read once)."""
    if not _CATALOG:
        found = {}

        def walk(node):
            if isinstance(node, dict):
                if isinstance(node.get("id"), str) and "capability" in node and "/" in node["id"]:
                    found[node["id"]] = node
                for value in node.values():
                    walk(value)
            elif isinstance(node, list):
                for value in node:
                    walk(value)
        try:
            with open(os.path.join(REPO, *CATALOG_PATH.split("/")), encoding="utf-8") as handle:
                walk(json.load(handle))
        except (OSError, ValueError):
            pass
        _CATALOG.append(found)
    return _CATALOG[0]


def offering_endpoint(options, key="endpoint"):
    """"POST /path" of a provider_options endpoint, or None when the Offering declares none."""
    endpoint = (options or {}).get(key)
    return "POST /" + endpoint.strip("/") if isinstance(endpoint, str) and endpoint.strip("/") else None


def live_endpoint(offering_id):
    """(api version or None, "POST /endpoint") a step of this Offering sends to create its upstream job, from the
    Catalog's provider_options (endpoint, api_version); None when the Offering or its endpoint is unknown."""
    options = (catalog_offerings().get(offering_id) or {}).get("provider_options") or {}
    endpoint = offering_endpoint(options)
    return (options.get("api_version") or None, endpoint) if endpoint else None


def accompanying_endpoints(offering_id):
    """["POST /path"] of the paid calls the service sends on its own after the create call of this Offering (#1022).
    Only Tripo has one: a generation or processing Offering that exports formats sends POST /models/convert
    (provider_options.convert_endpoint) for the selected formats; the Offering's public parameters make the main export
    required, so every step of such an Offering is bound to it, whatever extra formats are chosen."""
    options = (catalog_offerings().get(offering_id) or {}).get("provider_options") or {}
    endpoint = offering_endpoint(options, "convert_endpoint")
    return [endpoint] if endpoint else []


def target_catalog_problem(environ, run=None):
    """Why the checkout's Catalog may not be the target's (#1004): the bindings are read from this checkout, so when the
    release tool names the target's revision (EXPECT_SHA) the Catalog file must be the same at that revision, or a step
    could be bound to an endpoint or api_version the deployed service does not send. None when it is the same or no
    revision is named (a direct run against a local stack)."""
    revision = (environ.get("EXPECT_SHA") or "").strip()
    if not revision:
        return None
    run = run or subprocess.run
    try:
        result = run(["git", "diff", "--quiet", revision, "--", CATALOG_PATH], cwd=REPO, capture_output=True, timeout=60)
    except (OSError, subprocess.SubprocessError):
        return "cannot compare the checkout's Catalog with the target revision (git is not usable)"
    if result.returncode == 0:
        return None
    if result.returncode == 1:
        return (f"the checkout's {CATALOG_PATH} differs from the target revision {revision[:12]}: the declaration would be "
                "bound to endpoints the target may not send; check out the target revision first")
    return f"cannot compare the checkout's Catalog with the target revision {revision[:12]} (fetch it first)"


def offering_binding(offering_id):
    """{"provider", "capability", "version", "create", "accompanying"} of a Catalog Offering, or None when the Catalog
    does not know it. `create` is None for an Offering without a Catalog endpoint."""
    offering = catalog_offerings().get(offering_id)
    if offering is None:
        return None
    found = live_endpoint(offering_id)
    return {"provider": offering.get("provider_id") or offering_id.split("/")[0], "capability": offering.get("capability"),
            "version": found[0] if found else None, "create": found[1] if found else None,
            "accompanying": accompanying_endpoints(offering_id)}


# ------------------------------------------------------------------ the guard

def declared_live_3d_problems(provider, endpoint, issue_ref, entry_ids, register_path=None, read_issue=None,
                              endpoints=(), accompanying=()):
    """Why the real 3D call is not declared: a list of problems, empty when it is. `provider` limits the entries
    to that Provider (None: any 3D Provider, for a script whose Agent picks the Offering); `endpoint` ("POST /path"),
    when given, must be one of each entry's endpoints. `endpoints` is a list of (label, api version or None,
"POST /path"): every one must be an endpoint of at least one declared entry (of that api version when given), so the
declaration covers each call the script will send. `accompanying` has the same items for the paid calls the service
adds to a step by itself (Tripo's POST /models/convert, #1022): each must be listed by a declared entry, or by register
entries that are already `real` (a NOTICE then, see real_endpoint_notices), else it is refused.
`read_issue(number)` returns the Issue body."""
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
    for label, version, wanted, *owner in accompanying:
        owner = owner[0] if owner else provider

        def lists(entry):
            return (wanted in (entry.get("endpoints") or [])
                    and (not version or str(entry.get("api") or "").endswith(version))
                    and (owner is None or entry.get("provider") == owner))
        declared = any(lists(register[entry_id]) for entry_id in entry_ids)
        walked = any(entry.get("status") == "real" and lists(entry) for entry in register.values())
        if not declared and not walked:
            problems.append(f"step {label!r} also sends {wanted}{' (' + version + ')' if version else ''} (the service adds "
                            "it to the create call), which none of the declared register entries lists and no entry that "
                            "is already real lists either")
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
                             endpoints=(), accompanying=()):
    """Return the declaration {"issue", "register_entries"} to record in the evidence, or raise Refusal."""
    try:
        problems = declared_live_3d_problems(provider, endpoint, issue_ref, entry_ids, register_path, read_issue,
                                             endpoints, accompanying)
    except Refusal as error:
        problems = [str(error)]
    if problems:
        bound = provider is not None or bool(endpoint or endpoints or accompanying)
        raise Refusal(refusal_message(problems, agent_driven=not bound))
    return {"issue": parse_issue_ref(issue_ref), "register_entries": list(entry_ids)}


def check_arguments(arguments, environ, provider=None, endpoint=None, register_path=None, read_issue=None,
                    endpoints=(), accompanying=()):
    """(declaration, refusal) for a script that is about to start real 3D: the inputs come from its parsed
    arguments and environment. Exactly one of the two is None."""
    issue, entries = declaration_inputs(arguments, environ)
    try:
        return require_declared_live_3d(provider, endpoint, issue, entries, register_path, read_issue, endpoints,
                                        accompanying), None
    except Refusal as error:
        return None, str(error)


def check_argv(argv, environ, provider=None, endpoint=None, endpoints=(), accompanying=()):
    """check_arguments for a script that does not parse its command line with argparse (only the two declaration
    options are read from argv, the rest is ignored)."""
    parser = argparse.ArgumentParser(add_help=False, allow_abbrev=False)
    add_arguments(parser)
    arguments, _ = parser.parse_known_args(argv)
    return check_arguments(arguments, environ, provider, endpoint, endpoints=endpoints, accompanying=accompanying)


def parse_step_endpoint(text):
    """(step, api version or None, "METHOD /path") of a `STEP:VERSION:METHOD /path` binding (the version may be empty);
    None when it is not one."""
    parts = (text or "").split(":", 2)
    if len(parts) != 3 or not parts[0].strip() or not re.fullmatch(r"[A-Z]+ /\S*", parts[2].strip()):
        return None
    return parts[0].strip(), parts[1].strip() or None, parts[2].strip()


def real_endpoint_notices(provider, endpoints, register_path=None, accompanying=False):
    """NOTICE lines for the bound steps whose endpoint (of that api version) also appears in register entries that are
    already `real`: the declared entries are not real (checked above), but AGENTS.md "一个 API 只走一次" counts the
    Offering and parameter shape too, which the register does not record, so the operator checks this call is another
    one (the same advice as the endpoint-chain scripts' notice). `accompanying` words it for the paid calls the service
    adds to a step (#1022); an item's optional fourth element names the Provider whose entries count."""
    try:
        register = load_register(register_path or DEFAULT_REGISTER)
    except Refusal:
        return []
    notices = []
    for label, version, wanted, *owner in endpoints:
        owner = owner[0] if owner else provider
        walked = sorted(key for key, entry in register.items()
                        if entry.get("status") == "real" and (owner is None or entry.get("provider") == owner)
                        and wanted in (entry.get("endpoints") or [])
                        and (not version or str(entry.get("api") or "").endswith(version)))
        if walked:
            shown = ", ".join(walked[:3]) + (f" and {len(walked) - 3} more" if len(walked) > 3 else "")
            verb = "also sends" if accompanying else "sends"
            notices.append(f"NOTICE: step {label!r} {verb} {wanted}{' (' + version + ')' if version else ''}, which register "
                           f"entries already real also list ({shown}); one API is walked once, so make sure this "
                           "call is another Offering or parameter shape")
    return notices


def offering_bindings(offering_ids):
    """(steps, accompanying, provider, problem) for `require --offering`: the (Offering id, api version, "POST /create",
    provider) steps and (Offering id, version, "POST /path", provider) accompanying calls of Catalog Offerings that
    start real 3D upstream work. An Offering of a 2D capability or of a Provider that is not a 3D one (2D images,
    chat, local processing) sends nothing to a 3D upstream: no step, no problem. An unknown Offering, or a 3D one
    without a Catalog endpoint, cannot be bound: a problem."""
    steps, accompanying, providers = [], [], set()
    for offering_id in offering_ids:
        binding = offering_binding(offering_id)
        if binding is None:
            return [], [], None, f"Offering {offering_id!r} is not in the Catalog ({CATALOG_PATH}); it cannot be bound"
        if binding["provider"] not in THREE_D_PROVIDERS or binding["capability"] in TWO_D_CAPABILITIES:
            continue
        if binding["create"] is None:
            return [], [], None, f"Offering {offering_id!r} has no Catalog endpoint; it cannot be bound"
        steps.append((offering_id, binding["version"], binding["create"], binding["provider"]))
        accompanying += [(offering_id, binding["version"], wanted, binding["provider"]) for wanted in binding["accompanying"]]
        providers.add(binding["provider"])
    if len(providers) > 1:
        return [], [], None, "the Offerings belong to several Providers (" + ", ".join(sorted(providers)) + "); bind one model"
    return steps, accompanying, next(iter(providers), None), None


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
    parser.add_argument("--offering", action="append", default=[], metavar="OFFERING_ID",
                        help="a Catalog Offering the caller chose at run time and will send: its create endpoint, api "
                             "version and accompanying calls are read from the Catalog and bound like --step-endpoint "
                             "(#1022); an Offering that is not a 3D upstream's (2D, chat) binds nothing")
    parser.add_argument("--register", metavar="PATH",
                        help="read the register entries from this register.json instead of the repository's (only for "
                             "tests with a synthetic register, #1032; the rules do not change)")
    add_arguments(parser)
    arguments, _ = parser.parse_known_args(argv[1:])  # the calling script's own options (--live ...) are not ours
    register_path = arguments.register
    if register_path is not None:
        if environ.get("ART_AI_LIVE_ACK"):
            # A script that forwards its own arguments here must not hand a real run a register in which an entry that
            # is already real reads as a gap: with the live switch on, only the repository's register.json is read.
            print("refusing to run: --register is for tests with a synthetic register only (#1032); it is not accepted "
                  "with ART_AI_LIVE_ACK set (a real run reads the repository's register.json)", file=sys.stderr)
            return 2
        if not register_path.strip():
            # An empty path must not quietly fall back to the repository's register.json.
            print("refusing to run: --register needs a path (#1032)", file=sys.stderr)
            return 2
        # Said before any verdict, so a refusal read from a synthetic register says so too.
        print(f"# register entries read from {register_path} (--register: tests with a synthetic register only)",
              file=sys.stderr)
    bindings, accompanying = [], []
    for text in arguments.step_endpoint:
        binding = parse_step_endpoint(text)
        if binding is None:
            print(f"refusing to run: --step-endpoint {text!r} is not STEP:VERSION:'METHOD /path'", file=sys.stderr)
            return 2
        bindings.append(binding)
    provider = arguments.provider
    if arguments.offering:
        steps, accompanying, offering_provider, problem = offering_bindings(arguments.offering)
        if problem:
            print("refusing to run: " + problem, file=sys.stderr)
            return 2
        if not steps and not bindings and not provider and not arguments.endpoint:
            # "not a 3D Offering" is read from this checkout's Catalog too: a target whose Catalog differs is refused.
            mismatch = target_catalog_problem(environ)
            if mismatch:
                print("refusing to run: " + mismatch, file=sys.stderr)
                return 2
            print("# not a real 3D upstream call (a 2D or non-3D Offering): nothing to declare", file=sys.stderr)
            return 0
        if steps and provider and provider != offering_provider:
            print(f"refusing to run: --provider {provider} does not match the Offering's Provider {offering_provider}",
                  file=sys.stderr)
            return 2
        provider = offering_provider or provider
        bindings += steps
    declaration, refusal = check_arguments(arguments, environ, provider, arguments.endpoint, register_path=register_path,
                                           endpoints=bindings, accompanying=accompanying)
    # The --offering bindings are read from this checkout's Catalog: as the endpoint-chain scripts and L4, refuse when
    # the release tool names a target revision (EXPECT_SHA) whose Catalog differs.
    mismatch = None if refusal or not arguments.offering else target_catalog_problem(environ)
    if refusal or mismatch:
        print(refusal or "refusing to run: " + mismatch, file=sys.stderr)
        return 2
    print(f"declared in Issue #{declaration['issue']}: " + ", ".join(declaration["register_entries"]))
    if bindings:
        for notice in (real_endpoint_notices(provider, bindings, register_path)
                       + real_endpoint_notices(provider, accompanying, register_path, accompanying=True)):
            print(notice, file=sys.stderr)
    elif provider is None and not arguments.endpoint:
        # Only an Agent-driven caller (no Provider, nothing bound) gets the "ticket to run" note, as refusal_message.
        print(ticket_note(declaration), file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
