#!/usr/bin/env bash
# Offline contract tests of scripts/smoke/check-provider-keys.sh (#743).
# No host, gateway or real key is used: the release root is a temporary directory, the keys are
# fixture strings, and curl is a stub (PROVIDER_KEYS_CURL, honoured only with PROVIDER_KEYS_TEST=1)
# that answers a status per base URL and per key (the check's fixed decoy key or the key under test)
# and records what it was sent (the URL, the key and the name of the header that carried it). Every case also asserts that the output holds no fixture key, no key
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
GEMINI_URL=http://gemini.example.invalid
GEMINI_PATH=v1beta/models/gemini-nano-banana-3:generateContent
OPENAI_URL=http://openai.example.invalid/v1/

cat >"$WORK/curl" <<'STUB'
#!/usr/bin/env bash
# Reads the -K - config from stdin, records the URL, the key and its header name, answers a fixed status:
# the decoy key gets STUB_DECOY_<GEMINI|OPENAI> (default 401), any other key STUB_<GEMINI|OPENAI> (default 400).
config=$(cat)
url=$(printf '%s\n' "$config" | sed -n 's/^url = "\(.*\)"$/\1/p')
header=$(printf '%s\n' "$config" | sed -n 's/^header = "\(.*\)"$/\1/p')
bearer=${header#*: }
bearer=${bearer#Bearer }
printf '%s %s \n' "$url" "$bearer" >>"$STUB_TRACE"
printf '%s\n' "${header%%: *}" >>"$STUB_TRACE.headers"
printf '%s\n' "$*" >>"$STUB_TRACE.argv"
case "$url:$bearer" in
  *gemini*:plinth-provider-keys-decoy*) status=${STUB_DECOY_GEMINI:-401} ;;
  *:plinth-provider-keys-decoy*) status=${STUB_DECOY_OPENAI:-401} ;;
  *gemini*) status=${STUB_GEMINI:-400} ;;
  *) status=${STUB_OPENAI:-400} ;;
esac
case "$status" in
  unreachable) printf '000'; exit 7 ;;
  timeout) printf '000'; exit 28 ;;
esac
printf '%s' "$status"
STUB
chmod +x "$WORK/curl"
export PROVIDER_KEYS_TEST=1 PROVIDER_KEYS_CURL="$WORK/curl" STUB_TRACE="$WORK/trace"

root() { # $1=name, rest=extra env lines; prints the release root holding production/runtime.env
  local dir="$WORK/$1"; shift
  mkdir -p "$dir/production"
  {
    echo "LLM_API_KEY=$CHAT"
    echo "LLM_BASE_URL=http://chat.example.invalid/v1"
    echo "GEMINI_NATIVE_BASE_URL=$GEMINI_URL"
    echo "OPENAI_BASE_URL=$OPENAI_URL"
    echo "TRIPO_API_KEY=unrelated-provider-key"
    printf '%s\n' "$@"
  } >"$dir/production/runtime.env"
  chmod 640 "$dir/production/runtime.env"
  echo "$dir"
}
run_check() { # $1=root, rest=arguments; sets OUT and CODE
  local dir=$1; shift
  : >"$STUB_TRACE"; : >"$STUB_TRACE.argv"; : >"$STUB_TRACE.headers"
  set +e; OUT=$(bash "$CHECK" "$@" "$dir" 2>&1); CODE=$?; set -e
}
no_secrets() { # $1=label; the backup time stamps are taken out first (their digits are no key length)
  local text
  text=$(printf '%s\n' "$OUT" | sed 's/bak-keys-[0-9TZ]*/bak-keys-<time>/g')
  for secret in "$CHAT" "$OTHER" "${CHAT:0:12}" "${OTHER:0:12}" "fixture-" "unrelated-provider-key" \
                example.invalid "${#CHAT}"; do
    case "$text" in *"$secret"*) echo "$OUT" >&2; fail "$1: the output holds '$secret'" ;; esac
  done
}
summary() { printf '%s\n' "$OUT" | grep '^PROVIDER-KEYS ' | tail -n 1; }
bytes() { shasum -a 256 "$1" | cut -d' ' -f1; }
# The octal mode of a file on GNU coreutils and on BSD: the first form whose option exists prints it, never both
# (GNU `stat -f` is --file-system and prints the file system's status).
mode_of() { if stat -c %a "$1" >/dev/null 2>&1; then stat -c %a "$1"; else stat -f %Lp "$1"; fi; }
backups_of() { ls "$1/production" | grep '^runtime.env.bak-keys-' || true; }
real_probes() { grep -vc ' plinth-provider-keys-decoy' "$STUB_TRACE" || true; }

# 1. Equal keys and both probes past authentication (400 for an empty body): pass.
dir=$(root equal "GEMINI_API_KEY=$CHAT" "OPENAI_API_KEY=\"$CHAT\"")
before=$(bytes "$dir/production/runtime.env")
run_check "$dir"
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass" ] || { echo "$OUT" >&2; fail "equal keys did not pass"; }
grep -q "^$GEMINI_URL/$GEMINI_PATH $CHAT " "$STUB_TRACE" && grep -q -- "-X POST" "$STUB_TRACE.argv" || { cat "$STUB_TRACE" >&2; fail "the Gemini probe is not the product path"; }
# A: a contrast probe, the fixed decoy key first, then the key under test, on the same endpoint.
[ "$(sed -n 1p "$STUB_TRACE")" = "$GEMINI_URL/$GEMINI_PATH plinth-provider-keys-decoy-not-a-key " ] &&
  [ "$(sed -n 2p "$STUB_TRACE")" = "$GEMINI_URL/$GEMINI_PATH $CHAT " ] || { cat "$STUB_TRACE" >&2; fail "no decoy probe before the key"; }
[ "$(wc -l <"$STUB_TRACE" | tr -d ' ')" = 4 ] || fail "not two probes per connection"
# curl reads no ~/.curlrc (-q first), follows no redirect and uses no proxy from the environment.
while read -r line; do
  [ "${line%% *}" = -q ] && [[ " $line " == *" --noproxy * "* ]] || fail "curl argv: $line"
  case " $line " in *" -L "* | *--location*) fail "the probe follows redirects" ;; esac
done <"$STUB_TRACE.argv"
grep -q "^${OPENAI_URL%/}/images/generations $CHAT " "$STUB_TRACE" || { cat "$STUB_TRACE" >&2; fail "the OpenAI probe is not the product path"; }
# The key header of each connection is the one the Catalog declares: x-goog-api-key for the Gemini native
# path (never Authorization: the gateway would not read it as the key), Authorization for OpenAI images.
[ "$(sed -n 1,2p "$STUB_TRACE.headers" | sort -u)" = x-goog-api-key ] &&
  [ "$(sed -n 3,4p "$STUB_TRACE.headers" | sort -u)" = Authorization ] || { cat "$STUB_TRACE.headers" >&2; fail "the probes' key headers"; }
grep -q -- "--data-binary {}" "$STUB_TRACE.argv" || fail "the probe body is not an empty JSON object"
! grep -q -- "$CHAT" "$STUB_TRACE.argv" || fail "a key reached curl's argv"
[ "$(bytes "$dir/production/runtime.env")" = "$before" ] || fail "a check rewrote runtime.env"
no_secrets "equal"
# The way release-env.py runs it: the script on stdin of `bash -s` (ssh <host> bash -s -- ...).
set +e; OUT=$(bash -s -- --mode check "$dir" <"$CHECK" 2>&1); CODE=$?; set -e
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass" ] || { echo "$OUT" >&2; fail "the piped run did not pass"; }
STUB_GEMINI=422 run_check "$dir"
[ "$CODE" = 0 ] || fail "422 for an empty body is past the authentication"
echo "PASS provider-keys/equal-and-authenticated"

# 1b. The contrast table (#743 A): only decoy 401/403 with key 400/422 passes; key 401/403 is
#     gateway-rejected; no answer is probe-unreachable; every other combination is probe-inconclusive.
while read -r decoy key want; do
  STUB_DECOY_GEMINI=$decoy STUB_GEMINI=$key run_check "$dir"
  got=$(summary)
  case "$want" in
    pass) [ "$CODE" = 0 ] && [ "$got" = "PROVIDER-KEYS status=pass" ] ;;
    *) [ "$CODE" = 1 ] && [ "$got" = "PROVIDER-KEYS status=fail reason=$want" ] ;;
  esac || { echo "$OUT" >&2; fail "decoy $decoy, key $key: want $want, got '$got'"; }
  [ "$want" = pass ] || printf '%s\n' "$OUT" | grep -q "^FAIL: $want GEMINI_API_KEY" || fail "decoy $decoy key $key: no FAIL line"
  no_secrets "contrast $decoy/$key"
done <<'TABLE'
401 400 pass
403 400 pass
401 422 pass
403 422 pass
401 401 gateway-rejected
401 403 gateway-rejected
400 401 gateway-rejected
401 200 probe-inconclusive
401 404 probe-inconclusive
401 405 probe-inconclusive
401 301 probe-inconclusive
401 429 probe-inconclusive
401 500 probe-inconclusive
401 503 probe-inconclusive
400 400 probe-inconclusive
200 400 probe-inconclusive
404 400 probe-inconclusive
429 400 probe-inconclusive
401 timeout probe-inconclusive
unreachable 400 probe-unreachable
401 unreachable probe-unreachable
TABLE
echo "PASS provider-keys/contrast-probe-table"

# 1c. F: PROVIDER_KEYS_CURL is honoured only with PROVIDER_KEYS_TEST=1; otherwise curl on PATH runs.
mkdir -p "$WORK/path"
printf '#!/usr/bin/env bash\ncat >/dev/null; echo ran >>"%s"; printf 000; exit 7\n' "$WORK/path-curl" >"$WORK/path/curl"
chmod +x "$WORK/path/curl"
: >"$WORK/path-curl"
OUT=$(PROVIDER_KEYS_TEST= PATH="$WORK/path:$PATH" run_check "$dir"; printf '%s' "$OUT")
[ "$(grep -c ran "$WORK/path-curl")" = 4 ] && [ ! -s "$STUB_TRACE" ] || fail "PROVIDER_KEYS_CURL replaced curl without PROVIDER_KEYS_TEST=1"
echo "PASS provider-keys/curl-hook-needs-the-test-flag"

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
STUB_OPENAI=403 run_check "$dir"
[ "$(summary)" = "PROVIDER-KEYS status=fail reason=gateway-rejected" ] || fail "an OpenAI 403 (fail-closed)"
echo "PASS provider-keys/401-and-403-fail"

# 4. A connection without its key (or Gemini without its base URL, which the product does not register)
#    is not enabled: named, not probed, not compared, not a failure. An empty OPENAI_BASE_URL is the
#    official default URL. The chat key is required once a connection is enabled; no runtime.env fails.
while read -r want lines; do
  dir=$(root "off-$RANDOM" $lines)
  run_check "$dir"
  [ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass not_enabled=$want" ] || { echo "$OUT" >&2; fail "not enabled ($lines)"; }
  for name in ${want//,/ }; do
    printf '%s\n' "$OUT" | grep -q "^NOT-ENABLED: $name " || fail "$name is not listed as not enabled"
    ! grep -q "${name%%_*}" <(cut -d' ' -f1 "$STUB_TRACE" | tr a-z A-Z) || fail "$name was probed"
  done
  no_secrets "not-enabled"
done <<TABLE
GEMINI_API_KEY OPENAI_API_KEY=$CHAT
GEMINI_API_KEY GEMINI_API_KEY= OPENAI_API_KEY=$CHAT
OPENAI_API_KEY GEMINI_API_KEY=$CHAT OPENAI_API_KEY=
GEMINI_API_KEY,OPENAI_API_KEY GEMINI_API_KEY=
TABLE
dir=$(root no-base "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT")
sed -i.tmp '/^GEMINI_NATIVE_BASE_URL=/d' "$dir/production/runtime.env" && rm -f "$dir/production/runtime.env.tmp"
run_check "$dir"
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass not_enabled=GEMINI_API_KEY" ] || { echo "$OUT" >&2; fail "Gemini without a base URL"; }
# A GEMINI_BASE_URL left from before #1124 is not read: it does not enable Gemini (the product ignores it too).
dir=$(root legacy-base "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT" "GEMINI_BASE_URL=$GEMINI_URL/v1")
sed -i.tmp '/^GEMINI_NATIVE_BASE_URL=/d' "$dir/production/runtime.env" && rm -f "$dir/production/runtime.env.tmp"
run_check "$dir"
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass not_enabled=GEMINI_API_KEY" ] && ! grep -q gemini "$STUB_TRACE" ||
  { echo "$OUT" >&2; fail "a leftover GEMINI_BASE_URL enabled Gemini"; }
# Only GEMINI_NATIVE_BASE_URL set: Gemini is enabled, and a key that differs from the chat key is found.
dir=$(root native-only "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT")
run_check "$dir"
[ "$CODE" = 1 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=keys-differ" ] &&
  printf '%s\n' "$OUT" | grep -q '^FAIL: keys-differ GEMINI_API_KEY' && ! printf '%s\n' "$OUT" | grep -q '^NOT-ENABLED' ||
  { echo "$OUT" >&2; fail "native-only Gemini not enabled or its differing key not found"; }
dir=$(root default-base "GEMINI_API_KEY=$CHAT" "OPENAI_API_KEY=$CHAT")
sed -i.tmp 's/^OPENAI_BASE_URL=.*/OPENAI_BASE_URL=/' "$dir/production/runtime.env" && rm -f "$dir/production/runtime.env.tmp"
run_check "$dir"
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass" ] &&
  grep -q "^https://api.openai.com/v1/images/generations $CHAT " "$STUB_TRACE" || { echo "$OUT" >&2; cat "$STUB_TRACE" >&2; fail "empty OPENAI_BASE_URL"; }
dir=$(root no-chat "GEMINI_API_KEY=$CHAT" "OPENAI_API_KEY=$CHAT")
sed -i.tmp '/^LLM_API_KEY=/d' "$dir/production/runtime.env" && rm -f "$dir/production/runtime.env.tmp"
run_check "$dir"
[ "$CODE" = 1 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=missing-variable" ] && [ ! -s "$STUB_TRACE" ] ||
  { echo "$OUT" >&2; fail "an enabled connection without the chat key"; }
mkdir -p "$WORK/no-file"
run_check "$WORK/no-file"
[ "$CODE" != 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=missing-variable" ] || fail "missing runtime.env"
echo "PASS provider-keys/not-enabled-connections-and-missing-variables"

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

# 7. align: back up (0600, the same bytes), rewrite atomically keeping the mode, probe again; only after
#    the probes pass are older backups pruned, keeping the newest two by default (#743 D).
dir=$(root align "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT" "# comment GEMINI_API_KEY=$OTHER")
printf 'older\n' >"$dir/production/runtime.env.bak-keys-20190101T000000000000Z"
printf 'old\n' >"$dir/production/runtime.env.bak-keys-20200101T000000000000Z"
original="$WORK/align-original.env"; cp "$dir/production/runtime.env" "$original"
run_check "$dir" --mode align
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass aligned=GEMINI_API_KEY" ] || { echo "$OUT" >&2; fail "align"; }
[ "$(backups_of "$dir" | wc -l | tr -d ' ')" = 2 ] && backups_of "$dir" | grep -qx runtime.env.bak-keys-20200101T000000000000Z ||
  { backups_of "$dir" >&2; fail "align did not keep the newest two backups"; }
backups=$(backups_of "$dir" | grep -v 20200101)
[ "$(bytes "$dir/production/$backups")" = "$(bytes "$original")" ] || fail "the backup is not the file before alignment"
[ "$(mode_of "$dir/production/$backups")" = 600 ] || fail "backup mode"
[ "$(mode_of "$dir/production/runtime.env")" = 640 ] ||
  fail "align changed the file mode"
grep -qx "GEMINI_API_KEY=$CHAT" "$dir/production/runtime.env" && grep -qx "# comment GEMINI_API_KEY=$OTHER" "$dir/production/runtime.env" &&
  grep -qx "TRIPO_API_KEY=unrelated-provider-key" "$dir/production/runtime.env" || fail "align rewrote the wrong lines"
[ "$(grep -c " $CHAT " "$STUB_TRACE")" = 2 ] || fail "align did not probe the aligned keys"
! ls -a "$dir/production" | grep -q '^\.runtime.env.align-' || fail "align left its temporary file"
no_secrets "align"
run_check "$dir" --mode align
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass" ] || fail "a second align had something to do"
# prod keeps at most one configuration copy: --keep-backups 0 removes every key backup once the probes pass.
dir=$(root align-keep0 "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$OTHER")
printf 'old\n' >"$dir/production/runtime.env.bak-keys-20200101T000000000000Z"
run_check "$dir" --mode align --keep-backups 0
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass aligned=GEMINI_API_KEY,OPENAI_API_KEY" ] &&
  [ -z "$(backups_of "$dir")" ] && grep -qx "OPENAI_API_KEY=$CHAT" "$dir/production/runtime.env" || { echo "$OUT" >&2; backups_of "$dir" >&2; fail "--keep-backups 0"; }
set +e; bash "$CHECK" --mode align --keep-backups x "$dir" >/dev/null 2>&1; code=$?; set -e
[ "$code" = 2 ] || fail "--keep-backups takes a number"
echo "PASS provider-keys/align-backs-up-rewrites-and-probes"

# 7b. A second alignment that fails keeps the backup of the first (the value from before any alignment).
dir=$(root align-twice "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT")
original="$WORK/align-twice-original.env"; cp "$dir/production/runtime.env" "$original"
run_check "$dir" --mode align
first=$(backups_of "$dir")
[ "$CODE" = 0 ] && [ -n "$first" ] || fail "first alignment"
sed -i.tmp "s/^OPENAI_API_KEY=.*/OPENAI_API_KEY=$OTHER/" "$dir/production/runtime.env" && rm -f "$dir/production/runtime.env.tmp"
second=$(bytes "$dir/production/runtime.env")
STUB_OPENAI=401 run_check "$dir" --mode align
[ "$CODE" = 1 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=gateway-rejected" ] || { echo "$OUT" >&2; fail "second alignment"; }
[ "$(backups_of "$dir")" = "$first" ] && [ "$(bytes "$dir/production/$first")" = "$(bytes "$original")" ] &&
  [ "$(bytes "$dir/production/runtime.env")" = "$second" ] || { backups_of "$dir" >&2; fail "the failed second alignment lost the first backup"; }
echo "PASS provider-keys/failed-second-align-keeps-the-first-backup"

# 7c. An older backup that cannot be removed is a warning; the aligned file is not called unchanged.
dir=$(root align-prune "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT")
mkdir -p "$dir/production/runtime.env.bak-keys-20190101T000000000000Z/held"
run_check "$dir" --mode align --keep-backups 0
[ "$CODE" = 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=pass aligned=GEMINI_API_KEY" ] &&
  grep -qx "GEMINI_API_KEY=$CHAT" "$dir/production/runtime.env" || { echo "$OUT" >&2; fail "a stuck old backup failed the alignment"; }
printf '%s\n' "$OUT" | grep -q '^WARN: ' && ! printf '%s\n' "$OUT" | grep -q unchanged || { echo "$OUT" >&2; fail "the prune failure is not a plain warning"; }
no_secrets "align-prune"
echo "PASS provider-keys/prune-failure-is-a-warning"

# 8. align, but the gateway still rejects the chat key: fail, and the file is restored.
dir=$(root align-rejected "GEMINI_API_KEY=$OTHER" "OPENAI_API_KEY=$CHAT")
before=$(bytes "$dir/production/runtime.env")
STUB_GEMINI=401 run_check "$dir" --mode align
[ "$CODE" != 0 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=gateway-rejected" ] || { echo "$OUT" >&2; fail "align rejected"; }
[ "$(bytes "$dir/production/runtime.env")" = "$before" ] && [ -z "$(ls "$dir/production" | grep bak-keys || true)" ] ||
  fail "a failed alignment left the rewrite or its backup"
STUB_DECOY_GEMINI=400 run_check "$dir" --mode align
[ "$CODE" = 1 ] && [ "$(summary)" = "PROVIDER-KEYS status=fail reason=probe-inconclusive" ] &&
  [ "$(bytes "$dir/production/runtime.env")" = "$before" ] || { echo "$OUT" >&2; fail "align with an inconclusive probe"; }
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
GEMINI_URL="https://$HOST:8443" OPENAI_URL="http://$HOST/openai/v1"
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
