#!/usr/bin/env bash
# Offline contract tests of scripts/smoke/check-provider-keys.sh (#743).
# No host, gateway or real key is used: the release root is a temporary directory, the keys are
# fixture strings, and curl is a stub (PROVIDER_KEYS_CURL) that answers a status per base URL and
# records what it was sent. Every case also asserts that the output holds no fixture key, no key
# prefix and no base URL.
#
#   bash scripts/smoke/test-provider-keys.sh
set -euo pipefail

HERE=$(cd "$(dirname "$0")" && pwd)
CHECK="$HERE/check-provider-keys.sh"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
fail() { echo "FAIL $*" >&2; exit 1; }

CHAT=fixture-chat-key-7b2e91d04c
OTHER=fixture-stale-key-3fa8c6e512
GEMINI_URL=http://gemini.example.invalid/v1
OPENAI_URL=http://openai.example.invalid/v1/

cat >"$WORK/curl" <<'STUB'
#!/usr/bin/env bash
# Reads the -K - config from stdin, records the URL and the bearer value, answers a fixed status.
config=$(cat)
url=$(printf '%s\n' "$config" | sed -n 's/^url = "\(.*\)"$/\1/p')
bearer=$(printf '%s\n' "$config" | sed -n 's/^header = "Authorization: Bearer \(.*\)"$/\1/p')
printf '%s %s \n' "$url" "$bearer" >>"$STUB_TRACE"
printf '%s\n' "$*" >>"$STUB_TRACE.argv"
case "$url" in
  *gemini*) status=${STUB_GEMINI:-400} ;;
  *) status=${STUB_OPENAI:-400} ;;
esac
[ "$status" != unreachable ] || { printf '000'; exit 7; }
printf '%s' "$status"
STUB
chmod +x "$WORK/curl"
export PROVIDER_KEYS_CURL="$WORK/curl" STUB_TRACE="$WORK/trace"

root() { # $1=name, rest=extra env lines; prints the release root holding production/runtime.env
  local dir="$WORK/$1"; shift
  mkdir -p "$dir/production"
  {
    echo "LLM_API_KEY=$CHAT"
    echo "LLM_BASE_URL=http://chat.example.invalid/v1"
    echo "GEMINI_BASE_URL=$GEMINI_URL"
    echo "OPENAI_BASE_URL=$OPENAI_URL"
    echo "TRIPO_API_KEY=unrelated-provider-key"
    printf '%s\n' "$@"
  } >"$dir/production/runtime.env"
  chmod 640 "$dir/production/runtime.env"
  echo "$dir"
}
run_check() { # $1=root, rest=arguments; sets OUT and CODE
  local dir=$1; shift
  : >"$STUB_TRACE"; : >"$STUB_TRACE.argv"
  set +e; OUT=$(bash "$CHECK" "$@" "$dir" 2>&1); CODE=$?; set -e
}
no_secrets() { # $1=label
  for secret in "$CHAT" "$OTHER" "${CHAT:0:12}" "${OTHER:0:12}" "fixture-" "unrelated-provider-key" \
                example.invalid "${#CHAT}"; do
    case "$OUT" in *"$secret"*) echo "$OUT" >&2; fail "$1: the output holds '$secret'" ;; esac
  done
}
summary() { printf '%s\n' "$OUT" | grep '^PROVIDER-KEYS ' | tail -n 1; }
bytes() { shasum -a 256 "$1" | cut -d' ' -f1; }

# 1. Equal keys and both probes past authentication (400 for an empty body): pass.
dir=$(root equal "GEMINI_API_KEY=$CHAT" "OPENAI_API_KEY=\"$CHAT\"")
before=$(bytes "$dir/production/runtime.env")
run_check "$dir"
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass" ] || { echo "$OUT" >&2; fail "equal keys did not pass"; }
grep -q "^$GEMINI_URL/chat/completions $CHAT " "$STUB_TRACE" && grep -q -- "-X POST" "$STUB_TRACE.argv" || { cat "$STUB_TRACE" >&2; fail "the Gemini probe is not the product path"; }
grep -q "^${OPENAI_URL%/}/images/generations $CHAT " "$STUB_TRACE" || { cat "$STUB_TRACE" >&2; fail "the OpenAI probe is not the product path"; }
grep -q -- "--data-binary {}" "$STUB_TRACE.argv" || fail "the probe body is not an empty JSON object"
! grep -q -- "$CHAT" "$STUB_TRACE.argv" || fail "a key reached curl's argv"
[ "$(bytes "$dir/production/runtime.env")" = "$before" ] || fail "a check rewrote runtime.env"
no_secrets "equal"
# The way release-env.py runs it: the script on stdin of `bash -s` (ssh <host> bash -s -- ...).
set +e; OUT=$(bash -s -- --mode check "$dir" <"$CHECK" 2>&1); CODE=$?; set -e
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass" ] || { echo "$OUT" >&2; fail "the piped run did not pass"; }
for status in 200 404 403 429; do
  STUB_GEMINI=$status run_check "$dir"
  [ "$CODE" = 0 ] || fail "status $status counts as authenticated"
done
echo "PASS provider-keys/equal-and-authenticated"

# 2. A key that differs from the chat key: fail keys-differ, nothing rewritten without the opt-in.
dir=$(root differ "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT")
before=$(bytes "$dir/production/runtime.env")
run_check "$dir"
[ "$CODE" != 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=keys-differ" ] || { echo "$OUT" >&2; fail "differing keys"; }
printf '%s\n' "$OUT" | grep -q 'GEMINI_API_KEY' || fail "the differing variable is not named"
[ "$(bytes "$dir/production/runtime.env")" = "$before" ] && [ -z "$(ls "$dir/production" | grep bak-keys || true)" ] ||
  fail "the check mode rewrote runtime.env"
no_secrets "differ"
run_check "$dir" --mode check
[ "$CODE" != 0 ] && [ "$(bytes "$dir/production/runtime.env")" = "$before" ] || fail "--mode check rewrote"
echo "PASS provider-keys/differ-fails-and-keeps-the-file"

# 3. The gateway rejects the key (401): fail gateway-rejected.
dir=$(root rejected "GEMINI_API_KEY=$CHAT" "OPENAI_API_KEY=$CHAT")
STUB_GEMINI=401 run_check "$dir"
[ "$CODE" != 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=gateway-rejected" ] || { echo "$OUT" >&2; fail "401"; }
no_secrets "rejected"
STUB_OPENAI=401 run_check "$dir"
[ "$(summary)" = "PROVIDER-KEYS status=fail reason=gateway-rejected" ] || fail "an OpenAI 401"
echo "PASS provider-keys/401-fails"

# 4. A missing or empty variable (key, chat key, base URL) or a missing runtime.env: fail missing-variable.
for lines in "OPENAI_API_KEY=$CHAT" "GEMINI_API_KEY=" "GEMINI_API_KEY=$CHAT"; do
  dir=$(root "missing-$RANDOM" "$lines")
  run_check "$dir"
  [ "$CODE" != 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=missing-variable" ] || { echo "$OUT" >&2; fail "missing ($lines)"; }
  [ ! -s "$STUB_TRACE" ] || fail "a probe ran with a variable missing"
  no_secrets "missing"
done
dir=$(root no-base "GEMINI_API_KEY=$CHAT" "OPENAI_API_KEY=$CHAT")
sed -i.tmp '/^GEMINI_BASE_URL=/d' "$dir/production/runtime.env" && rm -f "$dir/production/runtime.env.tmp"
run_check "$dir"
[ "$(summary)" = "PROVIDER-KEYS status=fail reason=missing-variable" ] || fail "missing base URL"
mkdir -p "$WORK/no-file"
run_check "$WORK/no-file"
[ "$CODE" != 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=missing-variable" ] || fail "missing runtime.env"
echo "PASS provider-keys/missing-variable-fails"

# 5. The gateway cannot be reached: fail probe-unreachable (not a skip).
dir=$(root unreachable "GEMINI_API_KEY=$CHAT" "OPENAI_API_KEY=$CHAT")
STUB_GEMINI=unreachable run_check "$dir"
[ "$CODE" != 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=probe-unreachable" ] || { echo "$OUT" >&2; fail "unreachable"; }
no_secrets "unreachable"
echo "PASS provider-keys/unreachable-fails"

# 6. plan: the differing keys are named, the probe uses the chat key, nothing is written.
dir=$(root plan "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$OTHER")
before=$(bytes "$dir/production/runtime.env")
run_check "$dir" --mode plan
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass would_align=GEMINI_API_KEY,OPENAI_API_KEY" ] ||
  { echo "$OUT" >&2; fail "plan"; }
[ "$(grep -c " $CHAT " "$STUB_TRACE")" = 2 ] && ! grep -q -- "$OTHER" "$STUB_TRACE" || fail "plan did not probe with the chat key"
[ "$(bytes "$dir/production/runtime.env")" = "$before" ] && [ -z "$(ls "$dir/production" | grep bak-keys || true)" ] ||
  fail "plan wrote something"
no_secrets "plan"
STUB_GEMINI=401 run_check "$dir" --mode plan
[ "$CODE" != 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=gateway-rejected" ] || fail "plan with a rejected chat key"
echo "PASS provider-keys/plan-is-read-only"

# 7. align: back up (0600, the same bytes), rewrite atomically keeping the mode, probe again, keep one backup.
dir=$(root align "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT" "# comment GEMINI_API_KEY=$OTHER")
printf 'old\n' >"$dir/production/runtime.env.bak-keys-20200101T000000Z"
original="$WORK/align-original.env"; cp "$dir/production/runtime.env" "$original"
run_check "$dir" --mode align
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass aligned=GEMINI_API_KEY" ] || { echo "$OUT" >&2; fail "align"; }
backups=$(ls "$dir/production" | grep '^runtime.env.bak-keys-' || true)
[ "$(printf '%s\n' "$backups" | wc -l | tr -d ' ')" = 1 ] && [ "$backups" != runtime.env.bak-keys-20200101T000000Z ] ||
  { echo "$backups" >&2; fail "align did not keep exactly one new backup"; }
[ "$(bytes "$dir/production/$backups")" = "$(bytes "$original")" ] || fail "the backup is not the file before alignment"
[ "$(stat -f %Lp "$dir/production/$backups" 2>/dev/null || stat -c %a "$dir/production/$backups")" = 600 ] || fail "backup mode"
[ "$(stat -f %Lp "$dir/production/runtime.env" 2>/dev/null || stat -c %a "$dir/production/runtime.env")" = 640 ] ||
  fail "align changed the file mode"
grep -qx "GEMINI_API_KEY=$CHAT" "$dir/production/runtime.env" && grep -qx "# comment GEMINI_API_KEY=$OTHER" "$dir/production/runtime.env" &&
  grep -qx "TRIPO_API_KEY=unrelated-provider-key" "$dir/production/runtime.env" || fail "align rewrote the wrong lines"
[ "$(grep -c " $CHAT " "$STUB_TRACE")" = 2 ] || fail "align did not probe the aligned keys"
no_secrets "align"
run_check "$dir" --mode align
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass" ] || fail "a second align had something to do"
echo "PASS provider-keys/align-backs-up-rewrites-and-probes"

# 8. align, but the gateway still rejects the chat key: fail, and the file is restored.
dir=$(root align-rejected "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT")
before=$(bytes "$dir/production/runtime.env")
STUB_GEMINI=401 run_check "$dir" --mode align
[ "$CODE" != 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=gateway-rejected" ] || { echo "$OUT" >&2; fail "align rejected"; }
[ "$(bytes "$dir/production/runtime.env")" = "$before" ] && [ -z "$(ls "$dir/production" | grep bak-keys || true)" ] ||
  fail "a failed alignment left the rewrite or its backup"
no_secrets "align-rejected"
echo "PASS provider-keys/align-then-401-fails-and-restores"

# 9. Usage errors exit 2 without reading anything.
set +e; bash "$CHECK" --mode bogus "$dir" >/dev/null 2>&1; code=$?; bash "$CHECK" >/dev/null 2>&1; code2=$?; set -e
[ "$code" = 2 ] && [ "$code2" = 2 ] || fail "usage errors"
echo "PASS provider-keys/usage"

# 10. No address leaves the check: neither the gateway host of a base URL (a fixture internal-looking name),
#     nor the release root, nor a Python traceback, on any path (pass, 401, unreachable, align, and a
#     runtime.env the check cannot read or parse). stdout and stderr are both in OUT.
HOST=gw-internal.corp-fixture.invalid
GEMINI_URL="https://$HOST:8443/v1" OPENAI_URL="http://$HOST/openai/v1"
leak_free() { # $1=label $2=release root
  no_secrets "$1"
  for marker in "$HOST" corp-fixture "$2" "$WORK" Traceback 'File "<stdin>"' Errno; do
    case "$OUT" in *"$marker"*) echo "$OUT" >&2; fail "$1: the output holds '$marker'" ;; esac
  done
}
dir=$(root host-equal "GEMINI_API_KEY=$CHAT" "OPENAI_API_KEY=$CHAT")
run_check "$dir"; leak_free host-pass "$dir"
STUB_GEMINI=401 run_check "$dir"; leak_free host-401 "$dir"
STUB_OPENAI=unreachable run_check "$dir"; leak_free host-unreachable "$dir"
[ "$(summary)" = "PROVIDER-KEYS status=fail reason=probe-unreachable" ] || fail "unreachable with a host"
dir=$(root host-align "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT")
run_check "$dir" --mode align; leak_free host-align "$dir"
dir=$(root host-align-401 "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT")
STUB_GEMINI=401 run_check "$dir" --mode align; leak_free host-align-401 "$dir"
dir=$(root host-garbled "GEMINI_API_KEY=$CHAT" "OPENAI_API_KEY=$CHAT")
printf '\377\376GEMINI_API_KEY=\377\n' >>"$dir/production/runtime.env"
run_check "$dir"; leak_free host-garbled "$dir"
[ "$(summary)" = "PROVIDER-KEYS status=fail reason=missing-variable" ] || { echo "$OUT" >&2; fail "a garbled runtime.env"; }
if [ "$(id -u)" != 0 ]; then
  dir=$(root host-unreadable "GEMINI_API_KEY=$CHAT" "OPENAI_API_KEY=$CHAT")
  chmod 000 "$dir/production/runtime.env"
  run_check "$dir"; chmod 600 "$dir/production/runtime.env"; leak_free host-unreadable "$dir"
  [ "$(summary)" = "PROVIDER-KEYS status=fail reason=missing-variable" ] || { echo "$OUT" >&2; fail "an unreadable runtime.env"; }
fi
echo "PASS provider-keys/no-address-root-or-traceback-in-the-output"
