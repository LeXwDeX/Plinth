#!/usr/bin/env bash
# Provider key consistency check (#743), run on the target host.
#
#   bash check-provider-keys.sh [--mode check|plan|align] <release root>
#   release-env.py pipes it over ssh: ssh <host> bash -s -- --mode <mode> <release root>
#
# It reads <release root>/production/runtime.env and checks that every pair of KEY_PAIRS holds the
# same value, then sends each PROBES entry one unbilled authentication probe: a POST with the empty
# JSON body {} to the endpoint the product itself calls (the httpjson join: the base URL without its
# trailing slash, "/", the Offering endpoint; Authorization: Bearer <key>, as the Catalog declares
# for both connections). An empty body names no model and no prompt, so nothing is generated or
# billed; 401 means the gateway refused the key, any other HTTP status means it got past the
# authentication. The key reaches curl only through its stdin config (-K -), never its argv.
#
# Modes:
#   check (default)  read-only; a differing pair fails (keys-differ).
#   plan             read-only; a differing pair is named (would_align=...) and its probe uses the
#                    chat key it would take. Used before a confirmation card.
#   align            the maintainer's own deployments only (release-env.py runs it only when the local,
#                    untracked environments file sets provider_keys.align_to_chat): every differing
#                    variable is rewritten to the chat key's value. runtime.env is first copied to
#                    runtime.env.bak-keys-<UTC time> (0600, the same bytes; older such copies are
#                    removed), the new file is written beside it and renamed over it with the old
#                    mode and owner, then the probes run again. A failed probe restores the old file.
#
# Output: PASS/FAIL lines with a reason class (keys-differ, gateway-rejected, missing-variable,
# probe-unreachable) and variable names, then one summary line
#   PROVIDER-KEYS status=pass|fail[ reason=<class>][ aligned=A,B| would_align=A,B]
# Never a key value, prefix, length or hash, never a base URL, host name or path of the release root, and
# no traceback (the helper's stderr is dropped). Exit 0 = pass, 1 = fail, 2 = usage.
# PROVIDER_KEYS_CURL replaces curl (tests); nothing else is read from the caller's environment.
set -u

# Pairs that must hold the same value: "<variable>:<the chat key it must equal>". GPT images read
# OPENAI_API_KEY (Catalog openai-images, api_key_setting openai_api_key); GPT_API_KEY is the second chat
# connection of LLM_CONNECTIONS and is not an image key.
KEY_PAIRS=(GEMINI_API_KEY:LLM_API_KEY OPENAI_API_KEY:LLM_API_KEY)
# Probes: "<key variable>:<base URL variable>:<endpoint of the Offering>".
PROBES=(GEMINI_API_KEY:GEMINI_BASE_URL:chat/completions OPENAI_API_KEY:OPENAI_BASE_URL:images/generations)
CURL=${PROVIDER_KEYS_CURL:-curl}
PROBE_SECONDS=20

envtool() { # $1=operation, rest=arguments; the parsing and the rewrite, names only on stdout
  # stderr is dropped: a traceback would carry paths of the release root. A failure shows as the exit code.
  python3 - "$@" 2>/dev/null <<'PY'
import os, re, shutil, sys, tempfile

LINE = re.compile(r"^([A-Za-z_][A-Za-z0-9_]*)=(.*)$")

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

operation, path, *rest = sys.argv[1:]
if operation == "scan":  # rest: the pairs, then "--", then the other required variables
    split = rest.index("--")
    pairs, required = [item.split(":") for item in rest[:split]], rest[split + 1:]
    found = values(read(path))
    names = [name for pair in pairs for name in pair] + required
    missing = sorted({name for name in names if not found.get(name, ("", ""))[0]})
    differ = [target for target, source in pairs
              if target not in missing and source not in missing and found[target][0] != found[source][0]]
    print("MISSING " + " ".join(missing))
    print("DIFFER " + " ".join(differ))
elif operation == "probe":  # rest: key variable, base URL variable, endpoint; a curl config on stdout
    key, base, endpoint = rest
    found = values(read(path))
    def quoted(text):
        return '"' + text.replace("\\", "\\\\").replace('"', '\\"') + '"'
    print("url = " + quoted(found[base][0].strip().rstrip("/") + "/" + endpoint))
    print("header = " + quoted("Authorization: Bearer " + found[key][0]))
elif operation == "align":  # rest: stamp, then the "<target>:<source>" pairs to rewrite
    stamp, *pairs = rest
    pairs = dict(item.split(":") for item in pairs)
    text = read(path)
    found = values(text)
    lines = []
    for line in text.splitlines(keepends=True):
        match = LINE.match(line)
        if match and match[1] in pairs:
            ending = line[len(line.rstrip("\r\n")):]
            line = f"{match[1]}={found[pairs[match[1]]][1]}{ending}"
        lines.append(line)
    directory, name = os.path.split(path)
    backup = os.path.join(directory, f"{name}.bak-keys-{stamp}")
    status = os.stat(path)
    descriptor = os.open(backup, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(descriptor, "wb") as handle:
        handle.write(text.encode("utf-8"))
        handle.flush()
        os.fsync(handle.fileno())
    descriptor, temporary = tempfile.mkstemp(dir=directory, prefix=f".{name}.align-")
    try:
        with os.fdopen(descriptor, "wb") as handle:
            handle.write("".join(lines).encode("utf-8"))
            handle.flush()
            os.fsync(handle.fileno())
        os.chmod(temporary, status.st_mode & 0o7777)
        if os.geteuid() == 0:
            os.chown(temporary, status.st_uid, status.st_gid)
        os.replace(temporary, path)
    except BaseException:
        os.unlink(temporary)
        raise
    for other in os.listdir(directory):
        if other.startswith(f"{name}.bak-keys-") and other != os.path.basename(backup):
            os.unlink(os.path.join(directory, other))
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

summary() { # $1=status [$2=reason] [$3=names suffix]; prints the summary and exits
  local line="PROVIDER-KEYS status=$1"
  [ -z "${2:-}" ] || line+=" reason=$2"
  [ -z "${3:-}" ] || line+=" $3"
  echo "$line"
  [ "$1" = pass ] && exit 0
  exit 1
}

main() {
  local mode=check
  if [ "${1:-}" = --mode ]; then
    mode=${2:-}; shift 2 || { echo "usage: check-provider-keys.sh [--mode check|plan|align] <release root>" >&2; exit 2; }
  fi
  case "$mode" in check | plan | align) ;; *) echo "usage: --mode must be check, plan or align" >&2; exit 2 ;; esac
  if [ "$#" != 1 ] || [ -z "$1" ]; then
    echo "usage: check-provider-keys.sh [--mode check|plan|align] <release root>" >&2; exit 2
  fi
  local env_file="$1/production/runtime.env"
  if [ ! -f "$env_file" ] || [ -L "$env_file" ]; then
    echo "FAIL: missing-variable production/runtime.env is missing or not a regular file"
    summary fail missing-variable
  fi
  local required=() probe
  for probe in "${PROBES[@]}"; do required+=("$(cut -d: -f2 <<<"$probe")"); done
  local scan missing differ
  scan=$(envtool scan "$env_file" "${KEY_PAIRS[@]}" -- "${required[@]}") || {
    echo "FAIL: missing-variable production/runtime.env could not be read"; summary fail missing-variable; }
  missing=$(sed -n 's/^MISSING //p' <<<"$scan")
  differ=$(sed -n 's/^DIFFER //p' <<<"$scan")
  if [ -n "$missing" ]; then
    echo "FAIL: missing-variable ${missing// /, }"
    summary fail missing-variable
  fi
  local names="" backup="" pair
  if [ -n "$differ" ]; then
    names=${differ// /,}
    case "$mode" in
      check)
        echo "FAIL: keys-differ ${differ// /, } must equal the chat key (LLM_API_KEY)"
        summary fail keys-differ ;;
      plan) echo "PLAN: would align ${differ// /, } to the chat key" ;;
      align)
        local targets=()
        for pair in "${KEY_PAIRS[@]}"; do
          case " $differ " in *" ${pair%%:*} "*) targets+=("$pair") ;; esac
        done
        backup=$(envtool align "$env_file" "$(date -u +%Y%m%dT%H%M%SZ)" "${targets[@]}") || {
          echo "FAIL: keys-differ ${differ// /, } could not be aligned (runtime.env is unchanged)"; summary fail keys-differ; }
        echo "ALIGNED: ${differ// /, } now equal the chat key (backup $(basename "$backup"))" ;;
    esac
  fi
  local key base endpoint use code status reason=""
  for probe in "${PROBES[@]}"; do
    IFS=: read -r key base endpoint <<<"$probe"
    use=$key
    if [ "$mode" = plan ]; then
      for pair in "${KEY_PAIRS[@]}"; do
        case " $differ " in *" ${pair%%:*} "*) [ "${pair%%:*}" != "$key" ] || use=${pair#*:} ;; esac
      done
    fi
    status=$(envtool probe "$env_file" "$use" "$base" "$endpoint" |
      "$CURL" -K - -s -o /dev/null -w '%{http_code}' --max-time "$PROBE_SECONDS" -X POST \
        -H 'Content-Type: application/json' --data-binary '{}' 2>/dev/null)
    code=$?
    if [ "$code" != 0 ] || ! [[ "$status" =~ ^[1-5][0-9][0-9]$ ]]; then
      echo "FAIL: probe-unreachable $key (no HTTP answer to the probe)"
      reason=${reason:-probe-unreachable}
    elif [ "$status" = 401 ]; then
      echo "FAIL: gateway-rejected $key (HTTP 401)"
      reason=${reason:-gateway-rejected}
    else
      echo "PASS: $key passes the gateway authentication (HTTP $status, nothing generated)"
    fi
  done
  if [ -n "$reason" ]; then
    if [ -n "$backup" ]; then
      envtool restore "$env_file" "$backup" && echo "RESTORED: runtime.env is back as before the alignment" ||
        echo "FAIL: the alignment could not be undone; the copy from before is $(basename "$backup")"
    fi
    summary fail "$reason"
  fi
  case "$mode:$names" in
    *:) summary pass ;;
    plan:*) summary pass "" "would_align=$names" ;;
    align:*) summary pass "" "aligned=$names" ;;
  esac
}

main "$@"
exit 2
