#!/usr/bin/env bash
# Provider key consistency check (#743), run on the target host.
#
#   bash check-provider-keys.sh [--mode check|plan|align] [--keep-backups N] <release root>
#   release-env.py pipes it over ssh: ssh <host> bash -s -- --mode <mode> <release root>
#
# It reads <release root>/production/runtime.env. A connection of CONNECTIONS is enabled when its key
# is set and it has a base URL (its own variable, or the documented default: OpenAI images use the
# official URL when OPENAI_BASE_URL is empty; Gemini images (Nano Banana 3, native generateContent)
# have none, so without GEMINI_NATIVE_BASE_URL the product does not register them, and a leftover
# GEMINI_BASE_URL is not read, docs/provider-configuration.md). A connection that is not enabled
# is listed (NOT-ENABLED, not_enabled=...) and neither compared nor probed. Every enabled key must
# equal the chat key LLM_API_KEY, which is then required.
#
# Each enabled connection gets an unbilled contrast probe on the endpoint the product itself calls
# (the httpjson join: the base URL without its trailing slash, "/", the Offering endpoint;
# the key in the header the Catalog declares for that connection: "Authorization: Bearer" for OpenAI
# images, "x-goog-api-key" for the Gemini native v1beta path, whose base URL is the gateway root
# without /v1): a POST with the empty JSON body {}, first
# with the fixed decoy key below (not any real key), then with the key under test. The gateways
# authenticate before they read the body (checked read-only on dev-test on 2026-11-29: decoy 401,
# chat key 400), so only "decoy 401/403 and key 400/422" passes; key 401/403 is gateway-rejected
# (403 fails closed), no HTTP answer is probe-unreachable, and every other combination (a 200 for an
# empty body, 3xx, 404, 405, 429, 5xx, a decoy that is let through, a timeout) is probe-inconclusive.
# The native v1beta route answered a decoy key with 401 in a live probe on 2026-12-10 (#1122), as the table
# expects, and the real key answered 400 for the empty body (no contents) in the same probe; the release run
# checks it again. A gateway that answers it differently shows as probe-inconclusive, never as a pass.
# An empty body names no model and no prompt, so nothing is generated or billed. The key reaches
# curl only through its stdin config (-K -), never its argv; curl reads no ~/.curlrc (-q), follows
# no redirect and uses no proxy (--noproxy '*').
#
# Modes:
#   check (default)  read-only; a differing pair fails (keys-differ).
#   plan             read-only; a differing pair is named (would_align=...) and its probe uses the
#                    chat key it would take. Used before a confirmation card.
#   align            the maintainer's own deployments: release-env.py asks for it only when the local,
#                    untracked environments file sets provider_keys.align_to_chat (the script itself
#                    can be run by hand). Every differing variable is rewritten to the chat key's
#                    value: runtime.env is first copied to runtime.env.bak-keys-<UTC time> (0600, the
#                    same bytes), the new file is written beside it as .runtime.env.align-* and renamed
#                    over it with the old mode and owner, then the probes run again. A failed probe
#                    restores the old file. Only after the probes pass are older backups pruned to the
#                    newest --keep-backups (default 2; 0 removes this one too, for prod, whose
#                    configuration copy already holds the file from before); a backup that cannot be
#                    removed is a warning. HUP/TERM remove the temporary file.
#
# Output: PASS/FAIL/PLAN/ALIGNED/RESTORED/NOT-ENABLED/WARN lines with a reason class (keys-differ,
# gateway-rejected, missing-variable, probe-unreachable, probe-inconclusive), variable names and HTTP
# status codes, then one summary line
#   PROVIDER-KEYS status=pass|fail[ reason=<class>][ aligned=A,B| would_align=A,B][ not_enabled=A,B]
# Never a key value, prefix, length or hash, never a base URL, host name or path of the release root, and
# no traceback (the helper's stderr is dropped). Exit 0 = pass, 1 = fail, 2 = usage, 3 = fail and
# runtime.env may differ from before the alignment (it could not be restored).
# PROVIDER_KEYS_CURL replaces curl only with PROVIDER_KEYS_TEST=1 (tests); nothing else is read from the
# caller's environment.
set -u

CHAT_KEY=LLM_API_KEY
# "<key variable>|<base URL variable>|<default base URL>|<endpoint of the Offering>|<key header prefix>".
# Gemini is the Catalog's gemini-native connection (Nano Banana 3, #1119/#1124): GEMINI_API_KEY with
# GEMINI_NATIVE_BASE_URL, no default. GPT images read OPENAI_API_KEY (Catalog openai-images,
# api_key_setting openai_api_key); GPT_API_KEY is the second chat connection of LLM_CONNECTIONS and is
# not an image key. None of the four variables has a deprecated alias.
CONNECTIONS=("GEMINI_API_KEY|GEMINI_NATIVE_BASE_URL||v1beta/models/gemini-nano-banana-3:generateContent|x-goog-api-key: "
  "OPENAI_API_KEY|OPENAI_BASE_URL|https://api.openai.com/v1|images/generations|Authorization: Bearer ")
DECOY=plinth-provider-keys-decoy-not-a-key
CURL=curl
[ "${PROVIDER_KEYS_TEST:-}" != 1 ] || CURL=${PROVIDER_KEYS_CURL:-curl}
PROBE_SECONDS=20

envtool() { # $1=operation, rest=arguments; the parsing and the rewrite, names only on stdout
  # stderr is dropped: a traceback would carry paths of the release root. A failure shows as the exit code.
  python3 - "$@" 2>/dev/null <<'PY'
import os, re, signal, sys, tempfile
from datetime import datetime, timezone

LINE = re.compile(r"^([A-Za-z_][A-Za-z0-9_]*)=(.*)$")
DECOY = "plinth-provider-keys-decoy-not-a-key"

def read(path):
    with open(path, "rb") as handle:
        return handle.read().decode("utf-8")

def values(text):
    found = {}
    for line in text.splitlines():
        match = LINE.match(line)
        if match:
            raw = match[2]
            found[match[1]] = (raw[1:-1] if len(raw) > 1 and raw[0] == raw[-1] and raw[0] in "'\"" else raw, raw)
    return found

def value(found, name):
    return found.get(name, ("", ""))[0]

operation, path, *rest = sys.argv[1:]
if operation == "scan":  # rest: the chat key variable, then the connections
    chat, *connections = rest
    found = values(read(path))
    on, off = [], []
    for item in connections:
        key, base, default, _, _ = item.split("|")
        (on if value(found, key) and (value(found, base).strip() or default) else off).append(key)
    missing = [chat] if on and not value(found, chat) else []
    differ = [key for key in on if not missing and value(found, key) != value(found, chat)]
    print("ON " + " ".join(on))
    print("OFF " + " ".join(off))
    print("MISSING " + " ".join(missing))
    print("DIFFER " + " ".join(differ))
elif operation == "probe":  # rest: key variable ("-" = the decoy), connection; a curl config on stdout
    key, connection = rest
    _, base, default, endpoint, header = connection.split("|")
    found = values(read(path))
    def quoted(text):
        return '"' + text.replace("\\", "\\\\").replace('"', '\\"') + '"'
    print("url = " + quoted((value(found, base).strip() or default).rstrip("/") + "/" + endpoint))
    print("header = " + quoted(header + (DECOY if key == "-" else value(found, key))))
elif operation == "align":  # rest: the "<target>:<source>" pairs to rewrite
    # Exit 3: nothing was replaced and no backup is left. Exit 4: replaced, then interrupted.
    pairs = dict(item.split(":") for item in rest)
    state = {"replaced": False}
    def stop(*_):
        sys.exit(4 if state["replaced"] else 3)
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGHUP, stop)
    directory, name = os.path.split(path)
    backup = temporary = None
    try:
        text = read(path)
        found = values(text)
        lines = []
        for line in text.splitlines(keepends=True):
            match = LINE.match(line)
            if match and match[1] in pairs:
                ending = line[len(line.rstrip("\r\n")):]
                line = f"{match[1]}={found[pairs[match[1]]][1]}{ending}"
            lines.append(line)
        status = os.stat(path)
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S%fZ")
        candidate = os.path.join(directory, f"{name}.bak-keys-{stamp}")
        descriptor = os.open(candidate, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        backup = candidate
        with os.fdopen(descriptor, "wb") as handle:
            handle.write(text.encode("utf-8"))
            handle.flush()
            os.fsync(handle.fileno())
        descriptor, temporary = tempfile.mkstemp(dir=directory, prefix=f".{name}.align-")
        with os.fdopen(descriptor, "wb") as handle:
            handle.write("".join(lines).encode("utf-8"))
            handle.flush()
            os.fsync(handle.fileno())
        os.chmod(temporary, status.st_mode & 0o7777)
        if os.geteuid() == 0:
            os.chown(temporary, status.st_uid, status.st_gid)
        os.replace(temporary, path)
        state["replaced"] = True
    except BaseException:
        if not state["replaced"]:
            for leftover in (temporary, backup):
                if leftover:
                    try:
                        os.unlink(leftover)
                    except OSError:
                        pass
            sys.exit(3)
        sys.exit(4)
    print(backup)
elif operation == "restore":  # rest: the backup written by align; renamed back over the file
    backup, = rest
    status = os.stat(path)
    os.chmod(backup, status.st_mode & 0o7777)
    if os.geteuid() == 0:
        os.chown(backup, status.st_uid, status.st_gid)
    os.replace(backup, path)
else:
    sys.exit(2)
PY
}

summary() { # $1=status [$2=reason] [$3=names suffix]; prints the summary and exits ($4 = exit code of a fail)
  local line="PROVIDER-KEYS status=$1"
  [ -z "${2:-}" ] || line+=" reason=$2"
  [ -z "${3:-}" ] || line+=" $3"
  [ -z "${OFF:-}" ] || line+=" not_enabled=${OFF// /,}"
  echo "$line"
  [ "$1" = pass ] && exit 0
  exit "${4:-1}"
}

usage() {
  echo "usage: check-provider-keys.sh [--mode check|plan|align] [--keep-backups N] <release root>" >&2
  exit 2
}

probe() { # $1=key variable or "-" (the decoy) $2=connection; prints the HTTP status, returns curl's exit code
  envtool probe "$env_file" "$1" "$2" |
    "$CURL" -q -K - -s -o /dev/null -w '%{http_code}' --noproxy '*' --max-time "$PROBE_SECONDS" -X POST \
      -H 'Content-Type: application/json' --data-binary '{}' 2>/dev/null
}

prune_backups() { # $1=the backup of this alignment; keeps the newest $keep backups, warns when one stays
  local directory=${1%/*} all=() name count
  for name in "$directory"/runtime.env.bak-keys-*; do [ -e "$name" ] && all+=("$name"); done
  count=${#all[@]}
  for name in "${all[@]}"; do
    [ "$count" -gt "$keep" ] || break
    count=$((count - 1))
    rm -f "$name" 2>/dev/null && [ ! -e "$name" ] ||
      echo "WARN: an older key backup could not be removed ($(basename "$name")); runtime.env stays aligned"
  done
}

main() {
  local mode=check keep=2
  while [ "$#" -gt 1 ]; do
    case "$1" in
      --mode) [ "$#" -gt 2 ] || usage; mode=$2; shift 2 ;;
      --keep-backups) [ "$#" -gt 2 ] && [[ "$2" =~ ^[0-9]+$ ]] || usage; keep=$2; shift 2 ;;
      *) usage ;;
    esac
  done
  case "$mode" in check | plan | align) ;; *) echo "usage: --mode must be check, plan or align" >&2; exit 2 ;; esac
  [ "$#" = 1 ] && [ -n "$1" ] || usage
  env_file="$1/production/runtime.env"
  OFF=""
  if [ ! -f "$env_file" ] || [ -L "$env_file" ]; then
    echo "FAIL: missing-variable production/runtime.env is missing or not a regular file"
    summary fail missing-variable
  fi
  local scan on missing differ connection key
  scan=$(envtool scan "$env_file" "$CHAT_KEY" "${CONNECTIONS[@]}") || {
    echo "FAIL: missing-variable production/runtime.env could not be read"; summary fail missing-variable; }
  on=$(sed -n 's/^ON //p' <<<"$scan")
  OFF=$(sed -n 's/^OFF //p' <<<"$scan")
  missing=$(sed -n 's/^MISSING //p' <<<"$scan")
  differ=$(sed -n 's/^DIFFER //p' <<<"$scan")
  for key in $OFF; do
    echo "NOT-ENABLED: $key (the key or the connection's base URL is not set; the connection is off, not checked)"
  done
  if [ -n "$missing" ]; then
    echo "FAIL: missing-variable ${missing// /, } (required once an image connection is enabled)"
    summary fail missing-variable
  fi
  local names="" backup="" code
  if [ -n "$differ" ]; then
    names=${differ// /,}
    case "$mode" in
      check)
        echo "FAIL: keys-differ ${differ// /, } must equal the chat key ($CHAT_KEY)"
        summary fail keys-differ ;;
      plan) echo "PLAN: would align ${differ// /, } to the chat key" ;;
      align)
        local targets=()
        for key in $differ; do targets+=("$key:$CHAT_KEY"); done
        trap 'rm -f "${env_file%/*}"/.runtime.env.align-* 2>/dev/null; exit 3' HUP TERM
        backup=$(envtool align "$env_file" "${targets[@]}")
        code=$?
        if [ "$code" = 3 ]; then
          echo "FAIL: keys-differ ${differ// /, } could not be aligned (runtime.env is unchanged)"; summary fail keys-differ
        elif [ "$code" != 0 ] || [ -z "$backup" ]; then
          echo "FAIL: keys-differ the alignment of ${differ// /, } was interrupted; compare runtime.env with its newest key backup"
          summary fail keys-differ "" 3
        fi
        echo "ALIGNED: ${differ// /, } now equal the chat key (backup $(basename "$backup"))" ;;
    esac
  fi
  local use decoy status dcode scode reason=""
  for connection in "${CONNECTIONS[@]}"; do
    key=${connection%%|*}
    case " $on " in *" $key "*) ;; *) continue ;; esac
    use=$key
    [ "$mode" != plan ] || case " $differ " in *" $key "*) use=$CHAT_KEY ;; esac
    decoy=$(probe - "$connection"); dcode=$?
    status=$(probe "$use" "$connection"); scode=$?
    if { [ "$dcode" != 0 ] && [ "$dcode" != 28 ]; } || { [ "$scode" != 0 ] && [ "$scode" != 28 ]; } ||
      { [ "$dcode" = 0 ] && ! [[ "$decoy" =~ ^[1-5][0-9][0-9]$ ]]; } || { [ "$scode" = 0 ] && ! [[ "$status" =~ ^[1-5][0-9][0-9]$ ]]; }; then
      echo "FAIL: probe-unreachable $key (no HTTP answer to the probe)"
      reason=${reason:-probe-unreachable}
    elif [ "$scode" = 0 ] && { [ "$status" = 401 ] || [ "$status" = 403 ]; }; then
      echo "FAIL: gateway-rejected $key (HTTP $status)"
      reason=${reason:-gateway-rejected}
    elif [ "$dcode$scode" = 00 ] && { [ "$decoy" = 401 ] || [ "$decoy" = 403 ]; } &&
      { [ "$status" = 400 ] || [ "$status" = 422 ]; }; then
      echo "PASS: $key passes the gateway authentication (decoy HTTP $decoy, key HTTP $status; nothing generated)"
    else
      [ "$dcode" = 0 ] || decoy=timeout
      [ "$scode" = 0 ] || status=timeout
      echo "FAIL: probe-inconclusive $key (decoy HTTP $decoy, key HTTP $status; want decoy 401/403 and key 400/422)"
      reason=${reason:-probe-inconclusive}
    fi
  done
  if [ -n "$reason" ]; then
    if [ -n "$backup" ]; then
      if envtool restore "$env_file" "$backup"; then
        echo "RESTORED: runtime.env is back as before the alignment"
      else
        echo "FAIL: the alignment could not be undone; the copy from before is $(basename "$backup")"
        summary fail "$reason" "" 3
      fi
    fi
    summary fail "$reason"
  fi
  if [ -n "$backup" ]; then
    trap - HUP TERM
    prune_backups "$backup"
  fi
  case "$mode:$names" in
    *:) summary pass ;;
    plan:*) summary pass "" "would_align=$names" ;;
    align:*) summary pass "" "aligned=$names" ;;
  esac
}

main "$@"
exit 2
