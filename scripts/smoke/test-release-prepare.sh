#!/usr/bin/env bash
# Offline contract tests of the prod prepare / activate / finish / discard entries (#733).
# No real SSH, Docker, forge or server is used: ssh/scp/gh/docker/curl are PATH mocks that
# record calls, and hosts are placeholders. A mock proves the command sequence and the refusal
# points only; it does not prove that a real docker save/load keeps the image ID, how long a
# transfer takes, or whether moving app.next into app recreates a container.
#
#   bash scripts/smoke/test-release-prepare.sh            run every case
#   RECORD_BASELINE=1 bash scripts/smoke/test-release-prepare.sh   print the default server traces
#   RECORD_BASELINE=root bash scripts/smoke/test-release-prepare.sh   the same under a simulated root
set -euo pipefail

SCRIPTS=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
fail() { echo "FAIL $*" >&2; exit 1; }

SHA=abcdef0123456789abcdef0123456789abcdef01
TAG=abcdef0-20261020T010203Z
PREV=1111111-20261001T000000Z
PREV_SHA=1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
IMAGE_ID=sha256:$(printf '1%.0s' $(seq 64))
OTHER_ID=sha256:$(printf '9%.0s' $(seq 64))
PREV_ID=sha256:$(printf '5%.0s' $(seq 64))
ZERO=$(printf '0%.0s' $(seq 64))
OTHER_TAG=9999999-20261101T000000Z
tree_digest() { # $1=directory: the digest release-server-steps.sh records (sorted path / content lines)
  python3 - "$1" <<'PY'
import hashlib, os, sys
root, lines = sys.argv[1], []
for directory, names, files in os.walk(root):
    for name in names + files:
        path = os.path.join(directory, name)
        value = ("link:" + os.readlink(path) if os.path.islink(path) else "dir" if os.path.isdir(path)
                 else hashlib.sha256(open(path, "rb").read()).hexdigest())
        lines.append(f"{os.path.relpath(path, root)}\t{value}\n")
print("sha256:" + hashlib.sha256("".join(sorted(lines)).encode()).hexdigest())
PY
}
file_sha() { python3 -c 'import hashlib,sys;print("sha256:"+hashlib.sha256(open(sys.argv[1],"rb").read()).hexdigest())' "$1"; }
LAYER_A=sha256:$(printf '2%.0s' $(seq 64))
LAYER_B=sha256:$(printf '3%.0s' $(seq 64))
LAYER_C=sha256:$(printf '4%.0s' $(seq 64))
LAYERS_SHA=$(printf '%s\n%s\n' "$LAYER_A" "$LAYER_B" | python3 -c 'import hashlib,sys;print("sha256:"+hashlib.sha256(sys.stdin.buffer.read()).hexdigest())')
RELEASE=v1.9.7
inspect_json() { # $1=id $2=revision $3=version label $4=release label [$5...=layers]
  python3 - "$@" <<'PY'
import json, sys
image_id, revision, version, release, *layers = sys.argv[1:]
labels = {"org.opencontainers.image.revision": revision, "org.opencontainers.image.version": version,
          "io.github.lexwdex.plinth.release": release}
print(json.dumps([{"Id": image_id, "RootFS": {"Type": "layers", "Layers": layers}, "Config": {"Labels": labels}}]))
PY
}

# ---------------------------------------------------------------------------
# Part A: server steps (mock docker/curl, stub capacity/preflight/retention).
# ---------------------------------------------------------------------------
SERVER="$WORK/server"
mkdir -p "$SERVER/bin" "$SERVER/images"
cat >"$SERVER/bin/docker" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
case "$1" in
  ps) echo "ps $*" >>"$S_TRACE"; [ "${S_CONTAINERS:-0}" = 0 ] || echo abc123 ;;
  build) echo "build $*" >>"$S_TRACE" ;;
  run)
    case "$*" in
      *'id -u artai'*) echo "run id-u ${*: -3:1}" >>"$S_TRACE"; echo "${S_RUN_IDS:-100 101}" ;;
      *write-check*) echo "run write-check" >>"$S_TRACE"; [ "${S_PROBE_FAIL:-0}" = 0 ] || exit 1 ;;
      *) exit 1 ;;
    esac ;;
  image)
    echo "image $*" >>"$S_TRACE"
    [ "$2" = inspect ] || exit 1
    file="$S_IMAGES/${3##*:}"
    [ -f "$file" ] && cat "$file" || exit 1 ;;
  inspect)
    case "$*" in *Health.Status*) echo "inspect-health ${*: -1}" >>"$S_TRACE"; echo healthy; exit 0 ;; esac
    echo "inspect $*" >>"$S_TRACE"
    case "$*" in *State.Running*) [ "$(cat "$S_STATE")" = stopped ] && echo false || echo true; exit 0 ;; esac
    [ "${S_CONTAINERS:-0}" = 1 ] || exit 1
    running=$(cat "$S_STATE")
    [ "$running" != stopped ] || running=$(cat "$S_STATE.last")
    case "$*" in
      *'{{.Image}}'*)
        if [ "$running" = "${S_CANDIDATE:-candidate}" ]; then override=${S_CANDIDATE_IMAGE_ID:-}; else override=${S_RUNNING_IMAGE_ID:-}; fi
        if [ -n "$override" ]; then echo "$override"; else sed -n 's/^\[{"Id": "\([^"]*\)".*/\1/p' "$S_IMAGES/$running"; fi ;;
      *Mounts*) ;;
      *revision*) echo "art-ai-go-production:$running ${S_RUNNING_REVISION:-}" ;;
      *) echo "art-ai-go-production:$running" ;;
    esac ;;
  rmi | rm) echo "$*" >>"$S_TRACE"; [ "${S_RMI_FAIL:-0}" = 0 ] || exit 1 ;;
  images) echo "images $*" >>"$S_TRACE" ;;
  compose)
    printf 'compose %s | bind=%s db=%s\n' "$*" "${GO_WEB_BIND_IP:-}" "${GO_PROD_DB_DIR:-}" >>"$S_TRACE"
    case " $* " in
      *' up '*)
        echo "$GO_IMAGE_TAG" >"$S_STATE"; echo "$GO_IMAGE_TAG" >"$S_STATE.last"
        mkdir -p "$GO_PROD_LOG_DIR"
        printf '{"level":"DEBUG","marker":"debug-log-ready"}\n' >>"$GO_PROD_LOG_DIR/art-ai.log"
        if [ "$GO_IMAGE_TAG" = "${S_CANDIDATE:-candidate}" ]; then
          [ "${S_UP_FAIL:-0}" = 0 ] || exit 1
          printf candidate >"$GO_PROD_DB_DIR/candidate-marker"
        fi ;;
      *' stop '*) echo stopped >"$S_STATE"; [ "${S_STOP_FAIL:-0}" = 0 ] || exit 1 ;;
    esac ;;
  *) echo "unexpected docker $*" >&2; exit 1 ;;
esac
MOCK
cat >"$SERVER/bin/curl" <<'MOCK'
#!/usr/bin/env bash
echo "curl ${*: -1}" >>"$S_TRACE"
state=$(cat "$S_STATE")
if [ "$state" = stopped ] || { [ "${S_UNHEALTHY:-0}" = 1 ] && [ "$state" = "${S_CANDIDATE:-candidate}" ]; }; then printf 503; else printf 200; fi
MOCK
printf '#!/usr/bin/env bash\nexit 0\n' >"$SERVER/bin/sleep"
# mv, chmod and python3 are traced too (inline python by a checksum of its code), then run for real.
for tool in mv chmod; do
  printf '#!/usr/bin/env bash\necho "%s $*" >>"$S_TRACE"\nexec %s "$@"\n' "$tool" "$(command -v "$tool")" >"$SERVER/bin/$tool"
done
# Round 4: `id -u` answers S_FAKE_UID (1000 unless a case simulates root with 0), so the traces do not
# depend on who runs the test; chown only records (it runs in the root-only branches alone).
cat >"$SERVER/bin/id" <<'MOCK'
#!/usr/bin/env bash
if [ "$#" = 1 ] && [ "$1" = -u ]; then echo "$S_FAKE_UID"; exit 0; fi
exec /usr/bin/id "$@"
MOCK
printf '#!/usr/bin/env bash\necho "chown $*" >>"$S_TRACE"\n' >"$SERVER/bin/chown"
cat >"$SERVER/bin/python3" <<'MOCK'
#!/usr/bin/env bash
line="python3"; previous=""
for arg in "$@"; do
  if [ "$previous" = -c ]; then line="$line <code $(printf '%s' "$arg" | cksum | cut -d' ' -f1)>"; else line="$line $arg"; fi
  previous=$arg
done
echo "$line" >>"$S_TRACE"
exec "$S_REAL_PYTHON" "$@"
MOCK
cat >"$SERVER/bin/tar" <<'MOCK'
#!/usr/bin/env bash
echo "tar $*" >>"$S_TRACE"
case " $* " in *' -xf '*) [ "${S_RESTORE_FAIL:-0}" = 0 ] || exit 1 ;; esac
exec /usr/bin/tar "$@"
MOCK
chmod +x "$SERVER/bin/"*

new_root() { # $1=name; prints the root path
  local root="$SERVER/$1"
  mkdir -p "$root/app/scripts" "$root/production/data" "$root/production/storage-go" "$root/production/web-data"
  cp "$SCRIPTS/release-lock.py" "$root/app/scripts/release-lock.py"
  touch "$root/app/docker-compose.go-production.yml" "$root/app/Dockerfile.go-runtime"
  cat >"$root/app/scripts/release-capacity.py" <<'STUB'
import os, sys
open(os.environ["S_TRACE"], "a").write("capacity " + " ".join(sys.argv[2:4]) + "\n")
STUB
  cat >"$root/app/scripts/retain-release-backups.py" <<'STUB'
import importlib.util, os, sys
# Loads the lock helper the way the real helper does (importlib), which would leave __pycache__ (#733 M2).
spec = importlib.util.spec_from_file_location("release_lock", os.path.join(os.path.dirname(__file__), "release-lock.py"))
spec.loader.exec_module(importlib.util.module_from_spec(spec))
open(os.environ["S_TRACE"], "a").write("backup-retention " + " ".join(sys.argv[1:]) + "\n")
if os.environ.get("S_BACKUP_RETENTION_FAIL") == "1":
    raise SystemExit(1)
# Round 4: --finish-tag and --discard-tag read every <tag>-*.txt report of the tag with the real
# helper's reports() (4096-byte limit per report), as its apply step does.
args = sys.argv[1:]
for flag in ("--finish-tag", "--discard-tag"):
    if flag in args:
        real = importlib.util.spec_from_file_location("retain", os.environ["S_REAL_HELPER"])
        helper = importlib.util.module_from_spec(real); real.loader.exec_module(helper)
        try:
            helper.reports(args[args.index("--root") + 1], {args[args.index(flag) + 1]})
        except helper.RetentionError as error:
            print("[retention] refused: %s" % error, file=sys.stderr); raise SystemExit(1)
STUB
  cat >"$root/app/scripts/cutover-go-production.sh" <<'STUB'
#!/usr/bin/env bash
echo "preflight $*" >>"$S_TRACE"
STUB
  cat >"$root/retention.py" <<'STUB'
import os, sys
open(os.environ["S_TRACE"], "a").write("retention " + " ".join(sys.argv[1:]) + "\n")
STUB
  printf "GO_APP_ENV='test'\n" >"$root/production/runtime.env"
  printf 'original' >"$root/production/data/marker"
  printf '%s\n' "$root"
}
with_next() { # $1=root: the prepared source tree next to the running one
  cp -R "$1/app" "$1/app.next"
  echo next >"$1/app.next/VERSION"
}

run_steps() { # $1=root $2=tag, rest=env assignments; sets RESULT
  local root=$1 tag=$2; shift 2
  : >"$S_TRACE"
  set +e
  # Without PYTHONDONTWRITEBYTECODE from the caller: the steps must set it themselves for the phases (M2).
  env -u PYTHONDONTWRITEBYTECODE PATH="$SERVER/bin:$PATH" RETENTION_SCRIPT="$root/retention.py" "$@" \
    bash "$SCRIPTS/release-server-steps.sh" "$tag" "$SHA" "$root" >"$root/out.log" 2>&1
  RESULT=$?
  set -e
}
normalized() { # $1=root: stable names for the root, the scripts and mktemp suffixes
  sed -E -e "s#$1#ROOT#g" -e "s#$SCRIPTS#SCRIPTS#g" -e 's/\.[A-Za-z0-9]{6}( |$)/.XXXXXX\1/g' "$S_TRACE"
}
export S_TRACE="$WORK/server-trace" S_STATE="$WORK/server-state" S_IMAGES="$SERVER/images" S_REAL_PYTHON
export S_FAKE_UID=1000 S_REAL_HELPER="$SCRIPTS/retain-release-backups.py"
S_REAL_PYTHON=$(command -v python3)
SHARED=(RELEASE_COMPOSE_PROJECT=dev_project RELEASE_PROTECT_PROJECTS=other_project)
STABLE=(RELEASE_COMPOSE_PROJECT=prod-project RELEASE_SINGLE_STACK=1 RELEASE_IMAGE_KEEP=1 RELEASE_ALLOW_BOOTSTRAP=1
  RELEASE_BACKUP_SCOPE=full RELEASE_BACKUP_KEEP=1)
running() { echo "$1" >"$S_STATE"; echo "$1" >"$S_STATE.last"; }

# A0. The default server sequences, recorded from the steps before #733, stay byte for byte.
baseline() { # $1=label; prints the normalized trace of one default scenario
  local root
  case "$1" in
    shared)
      root=$(new_root "base$S_FAKE_UID-shared"); running previous
      run_steps "$root" candidate S_CONTAINERS=1 "${SHARED[@]}" ;;
    stable)
      root=$(new_root "base$S_FAKE_UID-stable"); running previous
      printf 'services: {}\n' >"$root/production/compose.network.yml"
      run_steps "$root" candidate S_CONTAINERS=1 "${STABLE[@]}" GO_WEB_BIND_IP=127.0.0.9 \
        "GO_PROD_DB_DIR=$root/production/data" "GO_LEGACY_INPUT_ASSETS_DIR=$root/production/legacy-assets" \
        "RELEASE_EXTRA_COMPOSE_FILE=$root/production/compose.network.yml" RELEASE_BUILD_NETWORK=host RELEASE_VERSION=v1.9.6 ;;
    rollback)
      root=$(new_root "base$S_FAKE_UID-rollback"); running previous
      run_steps "$root" candidate S_CONTAINERS=1 S_UNHEALTHY=1 "${STABLE[@]}" ;;
    restart)
      root=$(new_root "base$S_FAKE_UID-restart"); running previous
      run_steps "$root" candidate S_CONTAINERS=1 S_STOP_FAIL=1 "${STABLE[@]}" ;;
    ephemeral)
      root=$(new_root "base$S_FAKE_UID-ephemeral"); running previous; touch "$root/app/docker-compose.go-ephemeral.yml"
      run_steps "$root" candidate S_CONTAINERS=1 "${SHARED[@]}" RELEASE_DATA_MODE=ephemeral ;;
    fake)
      root=$(new_root "base$S_FAKE_UID-fake"); running previous
      touch "$root/app/docker-compose.go-ephemeral.yml" "$root/app/docker-compose.go-fake-upstream.yml" "$root/app/Dockerfile.fake-upstream"
      run_steps "$root" candidate S_CONTAINERS=1 "${SHARED[@]}" RELEASE_DATA_MODE=ephemeral RELEASE_UPSTREAM_SHAPE=fake ;;
  esac
  echo "result=$RESULT"
  normalized "$root"
}
baselines() { for label in shared stable rollback restart ephemeral fake; do echo "== $label"; baseline "$label"; done; }
if [ "${RECORD_BASELINE:-0}" = 1 ]; then baselines; exit 0; fi
if [ "${RECORD_BASELINE:-0}" = root ]; then S_FAKE_UID=0 baselines; exit 0; fi
baselines >"$WORK/baseline.txt"
diff -u "$SCRIPTS/smoke/fixtures/release-server-default-traces.txt" "$WORK/baseline.txt" || fail "default server sequences changed"
# Round 4: the root-only branches (the chown of the log and legacy directories), recorded the same way.
S_FAKE_UID=0 baselines >"$WORK/baseline-root.txt"
diff -u "$SCRIPTS/smoke/fixtures/release-server-default-traces-root.txt" "$WORK/baseline-root.txt" ||
  fail "default server sequences changed under root"
echo "PASS server/default-sequences-unchanged"

# Phase environment of the prod stack: the loaded image, the prepared source tree, the release string.
image_file() { inspect_json "$@" >"$S_IMAGES/$TAG"; }
manifest() { # $1=root: two earlier successful releases, the running one last
  mkdir -p "$1/releases"
  printf '%s\n' "2222222-20260901T000000Z 2222222aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa 2026-09-01T00:00:00Z" \
    "$PREV $PREV_SHA 2026-10-01T00:00:00Z" >"$1/releases/manifest.txt"
}
phase_env() { # $1=root $2=phase
  printf '%s\n' "${STABLE[@]}" "RELEASE_PHASE=$2" "RELEASE_APP_DIR=$1/app.next" "RELEASE_IMAGE_ID=$IMAGE_ID" \
    "RELEASE_IMAGE_LAYERS_SHA=$LAYERS_SHA" "RELEASE_VERSION=$RELEASE" "GO_PROD_LOG_DIR=$1/production/logs"
  # M3: prepare names the marker its own unpack left.
  [ "$2" != prepare ] || echo "RELEASE_PREPARE_PENDING=4242"
  # activate carries the digest of the record the user approved on the card.
  [ "$2" != activate ] || [ ! -f "$1/releases/prepared.env" ] || echo "RELEASE_PREPARED_SHA=$(file_sha "$1/releases/prepared.env")"
}
prepared_root() { # $1=name; a running prod stack with app.next and the loaded image, not yet prepared
  local root
  root=$(new_root "$1"); with_next "$root"; manifest "$root"; running "$PREV"
  echo "tag=$TAG pid=4242 utc=2026-11-29T00:00:00Z" >"$root/releases/prepared.pending"
  image_file "$IMAGE_ID" "$SHA" "$TAG" "$RELEASE" "$LAYER_A" "$LAYER_B"
  inspect_json "$PREV_ID" "$PREV_SHA" "$PREV" v1.9.6 "$LAYER_C" >"$S_IMAGES/$PREV"
  printf '%s\n' "$root"
}
no_service_change() { # $1=label: nothing stopped, started, built or archived
  ! grep -q '^build\|^compose\|^tar\|^backup-retention\|^retention' "$S_TRACE" || { cat "$S_TRACE" >&2; fail "$1 changed the service"; }
}
record_value() { sed -n "s/^$2=//p" "$1/releases/prepared.env"; }

# A1. prepare: no build, no stop, nothing replaced; the record names the image and the running release.
root=$(prepared_root prepare)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 $(phase_env "$root" prepare) RELEASE_PREPARE_NOTES=smoke-report-without-image-id,real-2d-not-covered-gateway_down-x
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "prepare failed"; }
no_service_change prepare
grep -q "^image image inspect art-ai-go-production:$TAG" "$S_TRACE" || fail "prepare did not inspect the loaded image"
grep -qx "capacity prod-project-art-ai-go-1 before-prepare" "$S_TRACE" && ! grep -q '^capacity .* before-build$' "$S_TRACE" ||
  fail "prepare measured the build headroom"
grep -q "^preflight preflight .*--image-tag $TAG --source-commit $SHA --no-build" "$S_TRACE" || fail "prepare skipped the preflight"
! grep -q 'run write-check' "$S_TRACE" || fail "prepare probed the running log directory"
[ ! -e "$root/production/logs" ] || fail "prepare created the log directory"
[ ! -e "$root/app/VERSION" ] && [ -f "$root/app.next/VERSION" ] || fail "prepare replaced app/"
! ls -d "$root"/app.prev-* >/dev/null 2>&1 || fail "prepare moved app/ aside"
[ "$(wc -l <"$root/releases/manifest.txt" | tr -d ' ')" = 2 ] || fail "prepare wrote the manifest"
[ "$(record_value "$root" tag)" = "$TAG" ] && [ "$(record_value "$root" previous_tag)" = "$PREV" ] &&
  [ "$(record_value "$root" image_id)" = "$IMAGE_ID" ] && [ "$(record_value "$root" manifest_lines)" = 2 ] &&
  [ "$(record_value "$root" manifest_last)" = "$PREV $PREV_SHA 2026-10-01T00:00:00Z" ] &&
  [ "$(record_value "$root" log_owner)" = mismatch ] &&
  [ "$(record_value "$root" notes)" = smoke-report-without-image-id,real-2d-not-covered-gateway_down-x,log-owner-mismatch ] || { cat "$root/releases/prepared.env" >&2; fail "prepared record"; }
python3 - "$root/releases/prepared.env" "$SCRIPTS/release-promotion.py" <<'PY' || fail "the record does not parse"
import importlib.util, sys
spec = importlib.util.spec_from_file_location("p", sys.argv[2]); p = importlib.util.module_from_spec(spec); spec.loader.exec_module(p)
p.prepared_record(open(sys.argv[1]).read())
PY
[ "$(python3 -c 'import os,sys;print(oct(os.stat(sys.argv[1]).st_mode)[-3:])' "$root/releases/prepared.env")" = 600 ] || fail "record mode"
# F1: the record binds the prepared tree and the configuration, not only the image.
[[ "$(record_value "$root" app_tree_sha)" =~ ^sha256:[0-9a-f]{64}$ ]] &&
  [ "$(record_value "$root" runtime_env_sha)" = "$(file_sha "$root/production/runtime.env")" ] &&
  [ "$(record_value "$root" extra_compose_sha)" = none ] || { cat "$root/releases/prepared.env" >&2; fail "record digests"; }
[ ! -e "$root/releases/prepared.pending" ] || fail "prepare left its marker"
! find "$root/app.next" -name __pycache__ | grep -q . || fail "prepare left bytecode in app.next"
echo "PASS server/prepare-builds-and-replaces-nothing"

# A2. prepare refusals before any service change and without a record.
prepare_refused() { # $1=label $2=expected text, rest=extra env
  local label=$1 expected=$2; shift 2
  # shellcheck disable=SC2046
  run_steps "$root" "$TAG" S_CONTAINERS=1 $(phase_env "$root" prepare) "$@"
  [ "$RESULT" = 1 ] && grep -q "$expected" "$root/out.log" || { cat "$root/out.log" >&2; fail "prepare accepted: $label"; }
  no_service_change "$label"
  [ ! -e "$root/releases/prepared.env" ] || fail "$label left a record"
}
root=$(prepared_root prepare-id)
prepare_refused "another image ID" "image ID" "RELEASE_IMAGE_ID=$OTHER_ID"
root=$(prepared_root prepare-layers); image_file "$IMAGE_ID" "$SHA" "$TAG" "$RELEASE" "$LAYER_A" "$LAYER_C"
prepare_refused "other layers" "layer"
root=$(prepared_root prepare-label); image_file "$IMAGE_ID" "$SHA" "$TAG" v1.9.6 "$LAYER_A" "$LAYER_B"
prepare_refused "another release label" "labels"
root=$(prepared_root prepare-running); running "$TAG"
prepare_refused "tag already running" "already runs"
root=$(prepared_root prepare-marker-other); echo "tag=$TAG pid=777 utc=2026-11-29T00:00:01Z" >"$root/releases/prepared.pending"
prepare_refused "a later prepare took app.next" "prepared.pending"
root=$(prepared_root prepare-marker-missing); rm "$root/releases/prepared.pending"
prepare_refused "no marker" "prepared.pending"
root=$(prepared_root prepare-ephemeral)
prepare_refused "ephemeral data" "cannot be combined" RELEASE_DATA_MODE=ephemeral
prepare_refused "fake shape" "cannot be combined" RELEASE_DATA_MODE=ephemeral RELEASE_UPSTREAM_SHAPE=fake
prepare_refused "app dir outside the root" "RELEASE_APP_DIR" "RELEASE_APP_DIR=$SERVER/elsewhere"
root=$(prepared_root prepare-bootstrap)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=0 $(phase_env "$root" prepare)
[ "$RESULT" = 1 ] && grep -q 'bootstrap' "$root/out.log" || { cat "$root/out.log" >&2; fail "prepare took the bootstrap branch"; }
no_service_change bootstrap
root=$(new_root app-next-without-phase)
run_steps "$root" candidate S_CONTAINERS=1 "${SHARED[@]}" "RELEASE_APP_DIR=$root/app.next"
[ "$RESULT" = 1 ] && ! grep -q '^build\|^compose' "$S_TRACE" || fail "app.next accepted without a phase"
echo "PASS server/prepare-refusals"

# Prepared and ready to activate.
activated_root() { # $1=name; prepared and ready to activate
  local root
  root=$(prepared_root "$1")
  # shellcheck disable=SC2046
  run_steps "$root" "$TAG" S_CONTAINERS=1 $(phase_env "$root" prepare) >/dev/null
  [ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "prepare for $1 failed"; }
  printf '%s\n' "$root"
}
# A3. activate after prepare: drift checks pass, the configuration is copied, app.next replaces app,
#     then the ordinary stop / backup / up / health / manifest path runs without a build.
root=$(activated_root activate)
printf 'GO_IMAGE_TAG=%s\n' "$PREV" >"$root/production/compose.env"
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" $(phase_env "$root" activate)
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "activate failed"; }
! grep -q '^build\|^preflight' "$S_TRACE" || fail "activate built or re-ran the preflight"
[ "$(grep -c '^capacity prod-project-art-ai-go-1 before-stop$' "$S_TRACE")" = 2 ] && ! grep -q '^capacity .* before-build$' "$S_TRACE" ||
  fail "activate measured the build headroom"
stop_line=$(grep -n ' stop art-ai-go' "$S_TRACE" | head -1 | cut -d: -f1)
up_line=$(grep -n ' up -d --no-deps art-ai-go' "$S_TRACE" | head -1 | cut -d: -f1)
[ -n "$stop_line" ] && [ "$stop_line" -lt "$up_line" ] || fail "activate did not stop before up"
grep -q -- "-p prod-project -f $root/app/docker-compose.go-production.yml up -d --no-deps art-ai-go" "$S_TRACE" || fail "activate did not start from app/"
[ -f "$root/app/VERSION" ] && [ ! -e "$root/app.next" ] && ls -d "$root"/app.prev-* >/dev/null 2>&1 || fail "app.next was not moved into app/"
[ "$(tail -n 1 "$root/releases/manifest.txt" | cut -d' ' -f1-2)" = "$TAG $SHA" ] || fail "activate did not write the manifest"
[ -f "$root/backups/release-$TAG/data.tar" ] || fail "activate took no backup"
for name in runtime.env compose.env; do
  [ "$(python3 -c 'import os,sys;print(oct(os.stat(sys.argv[1]).st_mode)[-3:])' "$root/backups/config-previous/$name")" = 600 ] || fail "config copy $name"
done
grep -q 'run write-check' "$S_TRACE" && [ -d "$root/production/logs" ] || fail "activate skipped the log directory"
probe_line=$(grep -n 'run write-check' "$S_TRACE" | head -1 | cut -d: -f1)
[ "$probe_line" -gt "$stop_line" ] || fail "activate probed (and chowned) the running log directory before the stop"
grep -q "^image image inspect art-ai-go-production:$PREV" "$S_TRACE" || fail "activate did not check the rollback image"
# L1: activate locks with the running tree's helper and digests app.next before it runs any script in it.
digest_line=$(grep -n "^python3 - $root/app.next\$" "$S_TRACE" | head -1 | cut -d: -f1)
next_line=$(grep -n "^python3 $root/app.next/scripts/" "$S_TRACE" | head -1 | cut -d: -f1)
grep -q "^python3 $root/app/scripts/release-lock.py run " "$S_TRACE" && [ -n "$digest_line" ] && { [ -z "$next_line" ] || [ "$digest_line" -lt "$next_line" ]; } ||
  { grep -n 'python3' "$S_TRACE" >&2; fail "activate ran app.next code before checking its digest"; }
[ -f "$root/releases/prepared.env" ] || fail "activate removed the record before finish"
grep -q "^backup-retention .*--keep 1 --apply" "$S_TRACE" || fail "activate skipped the usual backup retention"
echo "PASS server/activate-switches-without-build"

# A4. drift: every check runs under the lock and before the service is stopped.
drift_refused() { # $1=label $2=expected text, rest=extra env
  local label=$1 expected=$2; shift 2
  # shellcheck disable=SC2046
  run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" $(phase_env "$root" activate) "$@"
  [ "$RESULT" = 1 ] && grep -q "$expected" "$root/out.log" || { cat "$root/out.log" >&2; fail "activate accepted: $label"; }
  no_service_change "$label"
  [ -d "$root/app.next" ] && [ ! -e "$root/app/VERSION" ] || fail "$label moved app.next"
}
root=$(activated_root drift-record); rm "$root/releases/prepared.env"
drift_refused "missing record" "no prepared release" "RELEASE_PREPARED_SHA=sha256:$ZERO"
root=$(activated_root drift-revision); sed -i.bak "s/^revision=.*/revision=$PREV_SHA/" "$root/releases/prepared.env"
drift_refused "record for another revision" "prepared record"
root=$(activated_root drift-running); running 3333333-20261101T000000Z
drift_refused "running release changed" "running release changed"
root=$(activated_root drift-manifest)
echo "3333333-20261101T000000Z 3333333aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa 2026-11-01T00:00:00Z" >>"$root/releases/manifest.txt"
drift_refused "manifest changed" "manifest changed"
root=$(activated_root drift-image); image_file "$OTHER_ID" "$SHA" "$TAG" "$RELEASE" "$LAYER_A" "$LAYER_B"
drift_refused "image replaced" "image ID"
root=$(activated_root drift-backup); mkdir -p "$root/backups/release-$TAG"
drift_refused "backup of this tag exists" "discard"
root=$(activated_root drift-tree); echo tampered >>"$root/app.next/VERSION"
drift_refused "a file in app.next changed" "app.next changed"
root=$(activated_root drift-runtime-env); echo "GO_EXTRA=1" >>"$root/production/runtime.env"
drift_refused "runtime.env changed" "runtime.env changed"
root=$(activated_root drift-approval)
drift_refused "the approved record is another one" "not the record approved" "RELEASE_PREPARED_SHA=sha256:$ZERO"
root=$(activated_root drift-rollback-image); mv "$S_IMAGES/$PREV" "$WORK/prev-image"
drift_refused "rollback image missing" "rollback image"
mv "$WORK/prev-image" "$S_IMAGES/$PREV"
root=$(activated_root drift-rollback-id)
drift_refused "rollback image is not the running image" "rollback image" "S_RUNNING_IMAGE_ID=$OTHER_ID"
root=$(activated_root drift-bootstrap)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=0 $(phase_env "$root" activate)
[ "$RESULT" = 1 ] && [ -d "$root/app.next" ] || fail "activate took the bootstrap branch"
no_service_change "activate bootstrap"
echo "PASS server/activate-drift-refused-before-stop"

# A5. The rollback cases of an ordinary release, again through activate.
for failure in S_UNHEALTHY=1 S_UP_FAIL=1; do
  root=$(activated_root "rollback-${failure%%=*}")
  # shellcheck disable=SC2046
  run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" "$failure" $(phase_env "$root" activate)
  [ "$RESULT" = 1 ] || fail "activate succeeded with $failure"
  [ "$(cat "$S_STATE")" = "$PREV" ] || fail "previous release not restarted after $failure"
  [ ! -e "$root/production/data/candidate-marker" ] && [ "$(cat "$root/production/data/marker")" = original ] ||
    fail "data not restored after $failure"
  [ "$(wc -l <"$root/releases/manifest.txt" | tr -d ' ')" = 2 ] || fail "manifest written after $failure"
  ls "$root/production/reports/release-failures/$TAG-"*.txt >/dev/null || fail "no failure report after $failure"
  grep -q '^log_owner_restored=[01]$' "$root/production/reports/release-failures/$TAG-"*.txt || fail "report lacks log_owner_restored after $failure"
done
root=$(activated_root rollback-restore-fails)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" S_UNHEALTHY=1 S_RESTORE_FAIL=1 $(phase_env "$root" activate)
report="$root/production/reports/release-failures/$TAG-backup-restore-failed.txt"
[ "$RESULT" = 1 ] && grep -q '^log_owner_restored=[01]$' "$report" && grep -q '^log_owner_before=' "$report" ||
  { cat "$root/out.log" "$report" >&2; fail "backup-restore-failed report lacks the log owner"; }
root=$(activated_root rollback-stop)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" S_STOP_FAIL=1 $(phase_env "$root" activate)
[ "$RESULT" = 1 ] && [ "$(cat "$S_STATE")" = "$PREV" ] && grep -q 'previous service restored' "$root/out.log" ||
  { cat "$root/out.log" >&2; fail "stop failure through activate"; }
root=$(activated_root rollback-probe)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" S_PROBE_FAIL=1 $(phase_env "$root" activate)
[ "$RESULT" = 1 ] && [ "$(cat "$S_STATE")" = "$PREV" ] && [ -f "$root/production/reports/release-failures/$TAG-log-dir-not-writable.txt" ] &&
  [ ! -e "$root/production/data/candidate-marker" ] || { cat "$root/out.log" >&2; fail "probe failure after the stop"; }
root=$(activated_root rollback-candidate-image)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" S_CANDIDATE_IMAGE_ID="$OTHER_ID" $(phase_env "$root" activate)
[ "$RESULT" = 1 ] && [ "$(cat "$S_STATE")" = "$PREV" ] && [ "$(wc -l <"$root/releases/manifest.txt" | tr -d ' ')" = 2 ] &&
  [ -f "$root/production/reports/release-failures/$TAG-candidate-image-mismatch.txt" ] || { cat "$root/out.log" >&2; fail "candidate image not checked before the manifest"; }
echo "PASS server/activate-rollback"

# A6. finish: only after a verified activation; deletes this release's full backup and the record.
root=$(activated_root finish)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" $(phase_env "$root" activate)
[ "$RESULT" = 0 ] || fail "activate before finish failed"
run_steps "$root" "$TAG" S_CONTAINERS=1 S_RUNNING_REVISION="$SHA" "${STABLE[@]}" RELEASE_PHASE=finish
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "finish failed"; }
grep -qx "backup-retention --root $root --project prod-project --finish-tag $TAG --apply" "$S_TRACE" || fail "finish did not remove the release backup through the retention helper"
[ ! -e "$root/releases/prepared.env" ] && [ ! -e "$root/backups/config-previous" ] || fail "finish kept the record or the config copy"
no_service_change_but_retention() { ! grep -q '^build\|^compose\|^tar' "$S_TRACE" || fail "$1 changed the service"; }
no_service_change_but_retention finish
root=$(activated_root finish-not-active)
run_steps "$root" "$TAG" S_CONTAINERS=1 S_RUNNING_REVISION="$PREV_SHA" "${STABLE[@]}" RELEASE_PHASE=finish
[ "$RESULT" = 1 ] && grep -q 'does not run' "$root/out.log" && [ -f "$root/releases/prepared.env" ] || { cat "$root/out.log" >&2; fail "finish accepted a release that is not running"; }
no_service_change "finish refused"
for case_env in "S_UNHEALTHY=1:healthy" "S_CANDIDATE_IMAGE_ID=$OTHER_ID:image"; do
  root=$(activated_root "finish-${case_env%%=*}")
  # shellcheck disable=SC2046
  run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" $(phase_env "$root" activate)
  [ "$RESULT" = 0 ] || fail "activate before finish failed"
  run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" S_RUNNING_REVISION="$SHA" "${case_env%:*}" "${STABLE[@]}" RELEASE_PHASE=finish
  [ "$RESULT" = 1 ] && grep -q "${case_env##*:}" "$root/out.log" && [ -f "$root/releases/prepared.env" ] && [ -d "$root/backups/release-$TAG" ] ||
    { cat "$root/out.log" >&2; fail "finish accepted ${case_env%:*}"; }
done
echo "PASS server/finish"

# A6c (#743). Key alignment, the local opt-in: only activate takes RELEASE_ALIGN_PROVIDER_KEYS=1; the activated
# tree (app.next, now app/) runs the check after the last refusal before the stop (capacity before-stop), right
# before the stop command, with --keep-backups 0; a failure stops nothing, writes its own failure report and leaves
# runtime.env restored; finish and discard remove the runtime.env.bak-keys-* and .runtime.env.align-* copies.
aligned_root() { # $1=name; prepared with a stub key check inside app.next (part of the approved tree)
  local root
  root=$(prepared_root "$1")
  mkdir -p "$root/app.next/scripts/smoke"
  cat >"$root/app.next/scripts/smoke/check-provider-keys.sh" <<'STUB'
echo "keys-align $0 $*" >>"$S_TRACE"
root=${*: -1}
case "${S_ALIGN_FAIL:-0}" in
  1) exit 1 ;;
  3) echo "ALIGNED_MARK=1" >>"$root/production/runtime.env"; exit 3 ;;
esac
echo "ALIGNED_MARK=1" >>"$root/production/runtime.env"
STUB
  # shellcheck disable=SC2046
  run_steps "$root" "$TAG" S_CONTAINERS=1 $(phase_env "$root" prepare) >/dev/null
  [ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "prepare for $1 failed"; }
  printf '%s\n' "$root"
}
root=$(aligned_root align); approved=$(file_sha "$root/production/runtime.env")
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" $(phase_env "$root" activate) RELEASE_ALIGN_PROVIDER_KEYS=1
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "activate with alignment failed"; }
align_line=$(grep -n "^keys-align $root/app/scripts/smoke/check-provider-keys.sh --mode align --keep-backups 0 $root\$" "$S_TRACE" |
  head -1 | cut -d: -f1 || true)
stop_line=$(grep -n ' stop art-ai-go' "$S_TRACE" | head -1 | cut -d: -f1 || true)
[ -n "$align_line" ] && [ "$align_line" -lt "$stop_line" ] || { cat "$S_TRACE" >&2; fail "alignment did not run right before the stop"; }
capacity_line=$(grep -n 'capacity before-stop' "$root/out.log" | head -1 | cut -d: -f1 || true)
aligned_line=$(grep -n 'provider keys aligned' "$root/out.log" | head -1 | cut -d: -f1 || true)
[ -n "$capacity_line" ] && [ -n "$aligned_line" ] && [ "$capacity_line" -lt "$aligned_line" ] ||
  { cat "$root/out.log" >&2; fail "alignment ran before the last refusal before the stop"; }
[ "$(file_sha "$root/backups/config-previous/runtime.env")" = "$approved" ] && grep -q ALIGNED_MARK "$root/production/runtime.env" ||
  fail "the configuration copy is not the approved runtime.env, or the alignment was lost"
touch "$root/production/runtime.env.bak-keys-20261129T000000000000Z" "$root/production/.runtime.env.align-x1"
run_steps "$root" "$TAG" S_CONTAINERS=1 S_RUNNING_REVISION="$SHA" "${STABLE[@]}" RELEASE_PHASE=finish
[ "$RESULT" = 0 ] && ! ls -a "$root"/production | grep -q 'runtime.env.bak-keys-\|^\.runtime.env.align-' ||
  { cat "$root/out.log" >&2; fail "finish kept a key backup or alignment temporary"; }
for code in 1 3; do
  root=$(aligned_root "align-fails-$code"); before=$(file_sha "$root/production/runtime.env")
  # shellcheck disable=SC2046
  run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" S_ALIGN_FAIL=$code $(phase_env "$root" activate) RELEASE_ALIGN_PROVIDER_KEYS=1
  stage=provider-keys-align-failed
  [ "$code" = 1 ] || stage=provider-keys-restore-failed
  [ "$RESULT" = 1 ] && grep -q 'provider key alignment failed; previous service was not stopped' "$root/out.log" &&
    head -n 1 "$root/production/reports/release-failures/$TAG-$stage.txt" | grep -q "stage=$stage" ||
    { cat "$root/out.log" >&2; ls "$root/production/reports/release-failures" >&2 || true; fail "a failed alignment (exit $code) went on or wrote no $stage report"; }
  no_service_change "a failed alignment"
  ! grep -q ' stop art-ai-go' "$S_TRACE" || fail "a failed alignment stopped the service"
  if [ "$code" = 1 ]; then
    [ "$(file_sha "$root/production/runtime.env")" = "$before" ] || fail "a failed alignment changed runtime.env"
  fi
done
# discard after the failed alignment (the previous service runs): the key copies go with the preparation.
touch "$root/production/runtime.env.bak-keys-20261129T000000000000Z" "$root/production/.runtime.env.align-x2"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] && ! ls -a "$root"/production | grep -q 'runtime.env.bak-keys-\|^\.runtime.env.align-' ||
  { cat "$root/out.log" >&2; fail "discard kept a key backup or alignment temporary"; }
root=$(aligned_root align-not-asked)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" $(phase_env "$root" activate)
[ "$RESULT" = 0 ] && ! grep -q '^keys-align' "$S_TRACE" && ! grep -q ALIGNED_MARK "$root/production/runtime.env" ||
  fail "activate aligned without the word"
for phase in prepare finish discard; do
  root=$(aligned_root "align-$phase")
  # shellcheck disable=SC2046
  if [ "$phase" = prepare ]; then set -- $(phase_env "$root" prepare); else set -- "${STABLE[@]}" "RELEASE_PHASE=$phase"; fi
  run_steps "$root" "$TAG" S_CONTAINERS=1 "$@" RELEASE_ALIGN_PROVIDER_KEYS=1
  [ "$RESULT" = 1 ] && grep -q 'RELEASE_ALIGN_PROVIDER_KEYS=1 only applies' "$root/out.log" && ! grep -q '^keys-align' "$S_TRACE" ||
    { cat "$root/out.log" >&2; fail "$phase accepted the alignment word"; }
done
root=$(new_root align-no-phase)
run_steps "$root" candidate S_CONTAINERS=1 "${SHARED[@]}" RELEASE_ALIGN_PROVIDER_KEYS=1
[ "$RESULT" = 1 ] && ! grep -q '^build\|^compose' "$S_TRACE" || fail "an ordinary release accepted the alignment word"
echo "PASS server/activate-aligns-keys-only-when-asked"

# A6b (round 4). Capacity: prepare and activate build nothing, so they need no build headroom; the
# full backup still has to fit. The default before-build keeps its build headroom.
python3 - "$SCRIPTS/release-capacity.py" "$WORK" <<'PY' || fail "capacity profiles of the phases"
import importlib.util, json, pathlib, sys, tempfile
from unittest.mock import patch
sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("release_capacity", sys.argv[1])
c = importlib.util.module_from_spec(spec); spec.loader.exec_module(c)
root = pathlib.Path(tempfile.mkdtemp(dir=sys.argv[2])); production = root / "production"
mounts = []
for name, destination in ([("data", "data"), ("storage-go", "storage"), ("web-data", "web-data")] +
                          [("legacy-" + n, "legacy-" + n) for n in ("generated", "cache", "thumbnails", "assets")]):
    (production / name).mkdir(parents=True)
    mounts.append({"Type": "bind", "Source": str(production / name), "Destination": "/app/" + destination,
                   "RW": not name.startswith("legacy-")})
for name in ("app", "backups", "docker"):
    (root / name).mkdir()
def docker(*args):
    return str(root / "docker") if args[1] == "info" else json.dumps(mounts)
MIB = 1 << 20
class Recording:
    limit = 0
    def __init__(self): self.devices, self.need = {1: {"block": 4096}}, c.HEADROOM
    def filesystem(self, path): return 1
    def require(self, path, byte_count=0, inode_count=0): self.need += byte_count; return 1
    def verify(self):
        if self.need > Recording.limit: raise c.CapacityError("insufficient unreserved bytes or inodes")
def passes(phase, limit):
    Recording.limit = limit
    with patch.object(c, "Capacity", Recording), patch.object(c, "command", docker), \
            patch.object(c, "tree", lambda path, apparent=True: (MIB, 10, MIB)):
        try:
            c.check(root, "container", phase, root / "backups/release-test")
            return True
        except c.CapacityError:
            return False
between = c.HEADROOM + c.BUILD_HEADROOM // 2  # the full backup fits, the build headroom does not
short = c.HEADROOM + MIB                     # not even the full backup fits
assert not passes("before-build", between), "the default before-build lost its build headroom"
for phase in ("before-prepare", "before-stop"):
    assert passes(phase, between), phase + " refused although the full backup fits"
    assert not passes(phase, short), phase + " accepted although the full backup does not fit"
PY
echo "PASS server/phase-capacity-without-build-headroom"

# A7. discard: keeps evidence, removes app.next, the record and the loaded image; never the running one.
# Round 4: the evidence is outside the <tag>-*.txt failure reports the retention helper reads.
evidence_of() { printf '%s' "$1/production/reports/release-failures/discarded/$TAG.txt"; }
root=$(activated_root discard)
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "discard failed"; }
[ ! -e "$root/app.next" ] && [ ! -e "$root/releases/prepared.env" ] || fail "discard kept app.next or the record"
grep -qx "rmi art-ai-go-production:$TAG" "$S_TRACE" || fail "discard did not remove the loaded image"
grep -q "^tag=$TAG " "$(evidence_of "$root")" || fail "discard left no evidence"
no_service_change discard
root=$(activated_root discard-failed-activation)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" S_UNHEALTHY=1 $(phase_env "$root" activate)
[ "$RESULT" = 1 ] && [ -d "$root/backups/release-$TAG" ] || fail "failed activation left no snapshot"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "discard after a failed activation failed"; }
grep -qx "backup-retention --root $root --project prod-project --discard-tag $TAG --apply" "$S_TRACE" || fail "discard did not remove the failed snapshot through the retention helper"
discard_line=$(grep -n "discard-tag" "$S_TRACE" | cut -d: -f1)
[ -f "$(evidence_of "$root")" ] && [ -n "$discard_line" ] || fail "discard evidence"
grep -q "^tag=$TAG sha=$SHA stage=discarded " "$(evidence_of "$root")" || fail "discard evidence line"
# M1: the failure reports of the tag move into the evidence; a later discard appends.
grep -q "stage=unhealthy-after-up" "$(evidence_of "$root")" &&
  [ ! -e "$root/production/reports/release-failures/$TAG-unhealthy-after-up.txt" ] || fail "the failure report was not merged into the evidence"
rm -rf "$root/backups/release-$TAG"  # what the real helper removed (the stub only records its call)
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] && [ "$(grep -c "^tag=$TAG sha=$SHA stage=discarded " "$(evidence_of "$root")")" = 2 ] &&
  grep -q "stage=unhealthy-after-up" "$(evidence_of "$root")" ||
  { cat "$root/out.log" "$(evidence_of "$root")" >&2; fail "a second discard overwrote the first evidence"; }
failed_activation() { # $1=name: an activation whose candidate was unhealthy and whose rollback was healthy
  local root
  root=$(activated_root "$1")
  # shellcheck disable=SC2046
  run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" S_UNHEALTHY=1 $(phase_env "$root" activate)
  [ "$RESULT" = 1 ] && [ -d "$root/backups/release-$TAG" ] || fail "failed activation left no snapshot"
  printf '%s\n' "$root"
}
discard_refused() { # $1=label $2=expected text, rest=extra env
  local label=$1 expected=$2; shift 2
  run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard "$@"
  [ "$RESULT" = 1 ] && grep -q "$expected" "$root/out.log" || { cat "$root/out.log" >&2; fail "discard accepted: $label"; }
  [ -d "$root/backups/release-$TAG" ] && ! grep -q '^backup-retention\|^rmi' "$S_TRACE" || fail "$label removed the snapshot or the image"
  [ ! -e "$(evidence_of "$root")" ] && [ ! -e "$root/production/reports/release-failures/$TAG-discarded.txt" ] ||
    fail "$label wrote discard evidence"
}
# F2: the snapshot of a rollback that did not end healthy may be the only copy of the data.
root=$(failed_activation discard-unrecovered); reports="$root/production/reports/release-failures"
for stage in backup-restore-failed rollback-start-failed rollback-also-unhealthy candidate-stop-failed; do
  rm -f "$reports/$TAG-"*.txt
  printf '%s\n' "tag=$TAG sha=$SHA stage=$stage previous_image_tag=$PREV" "utc=$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$reports/$TAG-$stage.txt"
  discard_refused "$stage" "$stage"
done
rm -f "$reports/$TAG-"*.txt
discard_refused "no failure report (interrupted)" "no failure report"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard RELEASE_DISCARD_RECOVERED=1
[ "$RESULT" = 0 ] && grep -qx "backup-retention --root $root --project prod-project --discard-tag $TAG --i-have-recovered --apply" "$S_TRACE" ||
  { cat "$root/out.log" >&2; fail "discard --i-have-recovered"; }
# M1: an earlier benign report of the same tag does not count for this preparation.
root=$(failed_activation discard-old-report)
for report in "$root/production/reports/release-failures/$TAG-"*.txt; do sed -i.bak 's/^utc=.*/utc=2000-01-01T00:00:00Z/' "$report"; rm -f "$report.bak"; done
discard_refused "only an older report" "no failure report"
# #741 point 3: once a later prepare has dropped the record, the reports of this activation are those not older than
# the snapshot's scope file (written when the activation began); no new file holds the start time.
root=$(failed_activation discard-scope-fallback); reports="$root/production/reports/release-failures"
rm -f "$root/releases/prepared.env" "$reports/$TAG-"*.txt
[ -f "$root/backups/release-$TAG/scope" ] || fail "the failed activation left no scope file"
TZ=UTC touch -t 202611011000.00 "$root/backups/release-$TAG/scope"
printf '%s\n' "tag=$TAG sha=$SHA stage=rollback-also-unhealthy previous_image_tag=$PREV" "utc=2026-11-01T09:59:59Z" >"$reports/$TAG-rollback-also-unhealthy.txt"
discard_refused "a report one second older than the scope file" "no failure report"
printf '%s\n' "tag=$TAG sha=$SHA stage=rollback-also-unhealthy previous_image_tag=$PREV" "utc=2026-11-01T10:00:00Z" >"$reports/$TAG-rollback-also-unhealthy.txt"
discard_refused "a report from the scope file's own second" "rollback-also-unhealthy"
rm -f "$reports/$TAG-"*.txt
printf '%s\n' "tag=$TAG sha=$SHA stage=unhealthy-after-up previous_image_tag=$PREV" "utc=2026-11-01T10:00:00Z" >"$reports/$TAG-unhealthy-after-up.txt"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] && grep -qx "backup-retention --root $root --project prod-project --discard-tag $TAG --apply" "$S_TRACE" ||
  { cat "$root/out.log" >&2; fail "discard did not take the report from the scope file's second"; }
# M1: interrupted after the stop and before the new start: the container is stopped.
root=$(failed_activation discard-stopped); echo stopped >"$S_STATE"
discard_refused "container stopped" "not running"
running "$PREV"
root=$(failed_activation discard-restore); mkdir -p "$root/backups/release-$TAG/restore/data"; touch "$root/backups/release-$TAG/restore/data/x"
discard_refused "restore staging not empty" "restore"
root=$(failed_activation discard-helper-fails)
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard S_BACKUP_RETENTION_FAIL=1
[ "$RESULT" = 1 ] && grep -q 'not removed' "$root/out.log" && ! grep -q '^rmi' "$S_TRACE" &&
  [ ! -e "$(evidence_of "$root")" ] || { cat "$root/out.log" >&2; fail "a refused helper still left discard evidence"; }
# Round 4: evidence of earlier discards of the same tag grows past the 4096-byte report limit of the
# helper; finish and discard (also with --i-have-recovered) of a later activation still pass its read.
root=$(failed_activation discard-grow); grown="$root"
report=$(ls "$root/production/reports/release-failures/$TAG-"*.txt | head -n 1)
for n in $(seq 40); do echo "note_$n=$(printf 'x%.0s' $(seq 60))"; done >>"$report"
[ "$(wc -c <"$report")" -lt 4096 ] || fail "the grown report itself is over the limit"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "the first discard of the grown evidence"; }
carry_evidence() { mkdir -p "$1/production/reports/release-failures"; cp -R "$grown/production/reports/release-failures/." "$1/production/reports/release-failures/"; }
root=$(failed_activation discard-grown-again); carry_evidence "$root"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] && [ "$(wc -c <"$(evidence_of "$root")")" -gt 4096 ] &&
  [ "$(grep -c "^tag=$TAG sha=$SHA stage=discarded " "$(evidence_of "$root")")" = 2 ] ||
  { cat "$root/out.log" >&2; fail "discard refused after the evidence grew past 4096 bytes"; }
root=$(failed_activation discard-grown-recovered); carry_evidence "$root"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard RELEASE_DISCARD_RECOVERED=1
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "discard --i-have-recovered refused after the evidence grew"; }
root=$(activated_root finish-grown)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" $(phase_env "$root" activate)
[ "$RESULT" = 0 ] || fail "activate before finish failed"
carry_evidence "$root"
run_steps "$root" "$TAG" S_CONTAINERS=1 S_RUNNING_REVISION="$SHA" "${STABLE[@]}" RELEASE_PHASE=finish
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "finish refused after the evidence grew"; }
# Round 4: the evidence keeps the newest DISCARD_EVIDENCE_KEEP discards of the tag.
keep=$(sed -n 's/^DISCARD_EVIDENCE_KEEP=\([0-9]*\)$/\1/p' "$SCRIPTS/release-server-steps.sh")
root=$(failed_activation discard-rotate); mkdir -p "$(dirname "$(evidence_of "$root")")"
for n in $(seq 12); do printf '%s\n' "tag=$TAG sha=$SHA stage=discarded previous_image_tag=$PREV" "utc=2026-01-$(printf %02d "$n")T00:00:00Z"; done >"$(evidence_of "$root")"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] && [ -n "$keep" ] && [ "$(grep -c "^tag=$TAG sha=$SHA stage=discarded " "$(evidence_of "$root")")" = "$keep" ] &&
  grep -q 'merged_report=' "$(evidence_of "$root")" && ! grep -q '^utc=2026-01-01T' "$(evidence_of "$root")" ||
  { cat "$root/out.log" >&2; fail "the discard evidence is not rotated to the newest ${keep:-DISCARD_EVIDENCE_KEEP}"; }
# Round 4: an evidence file of the earlier name <tag>-discarded.txt moves into the archive first.
root=$(failed_activation discard-legacy-name); legacy="$root/production/reports/release-failures/$TAG-discarded.txt"
{ printf '%s\n' "tag=$TAG sha=$SHA stage=discarded previous_image_tag=$PREV" "utc=2026-02-01T00:00:00Z"
  for n in $(seq 70); do echo "  note_$n=$(printf 'y%.0s' $(seq 60))"; done; } >"$legacy"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] && [ ! -e "$legacy" ] && grep -q '^utc=2026-02-01T00:00:00Z' "$(evidence_of "$root")" &&
  [ "$(grep -c "^tag=$TAG sha=$SHA stage=discarded " "$(evidence_of "$root")")" = 2 ] ||
  { cat "$root/out.log" >&2; fail "the evidence of the earlier name was not moved into the archive"; }
root=$(failed_activation discard-other-record)
# Since the failed activation another release was prepared: its record and app.next stay, and the
# helper run from app.next (it imports release-lock.py) leaves no bytecode there (M2).
before_rec=$(sed -n 's/^prepared_at=//p' "$root/releases/prepared.env")
with_next "$root"; sed -i.bak "s/^tag=.*/tag=$OTHER_TAG/" "$root/releases/prepared.env"
tree_before=$(tree_digest "$root/app.next")
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] && grep -q "^tag=$OTHER_TAG" "$root/releases/prepared.env" || { cat "$root/out.log" >&2; fail "discard removed the record of another tag"; }
grep -qx "python3 $root/app.next/scripts/retain-release-backups.py --root $root --project prod-project --discard-tag $TAG --apply" "$S_TRACE" || fail "discard did not use the newer helper"
[ "$(tree_digest "$root/app.next")" = "$tree_before" ] || { find "$root/app.next" -name __pycache__ >&2; fail "discard changed app.next (bytecode)"; }
: "$before_rec"
root=$(activated_root discard-running); running "$TAG"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 1 ] && [ -d "$root/app.next" ] && ! grep -q '^rmi' "$S_TRACE" || fail "discard touched the running release"
echo "PASS server/discard"

# ---------------------------------------------------------------------------
# Part B: local entries (mock ssh/scp/gh, real git and release-env.py).
# ---------------------------------------------------------------------------
mkdir -p "$WORK/bin" "$WORK/origin.git" "$WORK/repo" "$WORK/state" "$WORK/tmp"
git -C "$WORK/origin.git" init -q --bare
git -C "$WORK/repo" init -q
echo payload >"$WORK/repo/file.txt"
git -C "$WORK/repo" add file.txt
git -C "$WORK/repo" -c user.name=t -c user.email=t@example.invalid commit -q -m first
REV=$(git -C "$WORK/repo" rev-parse HEAD)
git -C "$WORK/repo" remote add origin "$WORK/origin.git"
git -C "$WORK/repo" push -q origin HEAD:main
DTAG="${REV:0:7}-20261019T000000Z"
cat >"$WORK/bin/ssh" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
host=$1; shift
command=$*
printf 'ssh %s %s\n' "$host" "$command" >>"$MOCK_TRACE"
case "$host:$command" in
  *':bash -s -- --mode '* | *':bash '*'/scripts/smoke/check-provider-keys.sh --mode '*)
    # #743: the provider key check, piped in or the host's own copy; answers MOCK_KEYS (a pass by default).
    cat >/dev/null
    summary=${MOCK_KEYS:-PROVIDER-KEYS status=pass}
    keys_exit=1; [ "${summary#*status=pass}" = "$summary" ] || keys_exit=0
    printf '%s\nPROVIDER-KEYS-EXIT=%s\n' "$summary" "$keys_exit" ;;
  *'-- docker load')
    echo "loaded $(shasum -a 256 | cut -d' ' -f1)" >>"$MOCK_TRACE"
    [ "${MOCK_LOAD_FAIL:-0}" = 0 ] || exit 1
    touch "$MOCK_STATE_DIR/loaded" ;;
  *'tar -x -C '*'app.next'*)
    if [ -n "${MOCK_UNPACK_EXIT:-}" ]; then cat >/dev/null; exit "$MOCK_UNPACK_EXIT"; fi
    echo "unpacked $(shasum -a 256 | cut -d' ' -f1)" >>"$MOCK_TRACE"
    # The unpack runs `rm -f <root>/releases/prepared.env` first, under the lock.
    case "$command" in *'rm -f '*prepared.env*) rm -f "$MOCK_RECORD" ;; esac ;;
  *':test -f '*smoke-*) [ -n "${MOCK_SMOKE:-}" ] || exit 1 ;;
  *':test -f '*prepared.env) [ -f "$MOCK_RECORD" ] || exit 1 ;;
  *':cat '*smoke-*) cat "$MOCK_SMOKE" ;;
  *':cat '*prepared.env) cat "$MOCK_RECORD" ;;
  *':cat '*release-failures*) [ -z "${MOCK_REPORTS:-}" ] || cat "$MOCK_REPORTS" ;;
  *'State.Running'*) echo "${MOCK_PROD_STATE:-true}" ;;
  root@prod*':cat '*manifest.txt) printf '%s\n' "${MOCK_PROD_MANIFEST:-$PREV_LINE}" ;;
  *':cat '*manifest.txt) printf '%s\n' "$MOCK_MANIFEST" ;;
  *":docker info --format '{{.Driver}}'")
    case "$host" in *dev*) echo "${MOCK_DEV_DRIVER:-overlayfs}" ;; *) echo "${MOCK_PROD_DRIVER:-overlayfs}" ;; esac ;;
  *':docker inspect -f '*revision*) printf '%s\n' "$MOCK_REVISION" ;;
  *":docker inspect -f '{{.Config.Image}}'"*) printf 'art-ai-go-production:%s\n' "$MOCK_PROD_RUNNING" ;;
  root@dev*':docker save '*) printf 'image-bytes'; [ "${MOCK_SAVE_FAIL:-0}" = 0 ] || exit 1 ;;
  root@dev*':docker image inspect '*) cat "$MOCK_DEV_IMAGE" ;;
  root@prod*':docker image inspect '*)
    if [ -f "$MOCK_STATE_DIR/loaded" ]; then cat "$MOCK_PROD_IMAGE"; elif [ -n "${MOCK_PROD_PRESENT:-}" ]; then cat "$MOCK_PROD_PRESENT"; fi ;;
  *'python3 - '*'/app.next')
    # The tree digest program sent by release-env.py activate (Codex #744); MOCK_TREE_SHA simulates a changed tree.
    cat >/dev/null
    printf '%s\n' "${MOCK_TREE_SHA:-sha256:$(printf '6%.0s' $(seq 64))}" ;;
  *'python3 - '*) cat >/dev/null; printf '{}\n' ;;
  *'release-steps.'*)
    [ "${MOCK_SERVER_FAIL:-0}" = 0 ] || exit 1
    # The (mocked) prepare phase leaves the record.
    case "$command" in *RELEASE_PHASE=prepare*) [ ! -f "$MOCK_RECORD.next" ] || cp "$MOCK_RECORD.next" "$MOCK_RECORD" ;; esac ;;
esac
MOCK
cat >"$WORK/bin/scp" <<'MOCK'
#!/usr/bin/env bash
printf 'scp %s\n' "$*" >>"$MOCK_TRACE"
MOCK
cat >"$WORK/bin/gh" <<'MOCK'
#!/usr/bin/env bash
printf 'gh %s\n' "$*" >>"$MOCK_TRACE"
case "$*" in *issues/comments/99) cat "$MOCK_GATE" ;; *) cat "$MOCK_NOTE" ;; esac
MOCK
chmod +x "$WORK/bin/"*
export PATH="$WORK/bin:$PATH" MOCK_TRACE="$WORK/trace" MOCK_NOTE="$WORK/note.json" MOCK_GATE="$WORK/gate.json" \
  MOCK_STATE_DIR="$WORK/state" MOCK_RECORD="$WORK/record.env" TMPDIR="$WORK/tmp" \
  MOCK_REVISION="$REV" MOCK_PROD_RUNNING="$PREV" MOCK_MANIFEST="$DTAG $REV 2026-10-19T00:00:00Z" \
  MOCK_DEV_IMAGE="$WORK/dev-image.json" MOCK_PROD_IMAGE="$WORK/prod-image.json" \
  PREV_LINE="$PREV $PREV_SHA 2026-10-01T00:00:00Z"
FORGE=https://forge.example.invalid/owner/project
export ART_AI_ENVIRONMENTS_FILE="$WORK/environments.json"
cat >"$ART_AI_ENVIRONMENTS_FILE" <<JSON
{"version": 1, "acceptance": {"forge_repo": "owner/project", "forge_url": "$FORGE", "issue": 7},
 "environments": {
  "dev-test": {"ssh": "root@dev.example.invalid", "root": "/srv/dev", "base_url": "http://dev.example.invalid:13333",
               "compose_project": "dev_project", "protect_projects": ["other_project"], "protected_paths": [],
               "data": "ephemeral"},
  "prod": {"ssh": "root@prod.example.invalid", "root": "/srv/prod", "base_url": "http://prod.example.invalid:13333",
           "compose_project": "prod-project", "promote_from": "dev-test", "protected_paths": [],
           "single_stack": {"image_keep": 1, "keep_source_snapshots": 1, "allow_bootstrap": true},
           "backup": {"scope": "full", "keep": 1}, "build": {"network": "host"}}}}
JSON
python3 - "$REV" "$DTAG" "$FORGE" "$MOCK_NOTE" "$MOCK_GATE" <<'PY'
import json, sys
revision, tag, forge, note_file, gate_file = sys.argv[1:]
check = {"status": "pass", "failed": 0, "passed": 3, "skipped": 0, "soft_failed": 0, "evidence": forge + "/issues/7#issuecomment-1"}
report = {"prod_promotion": 2, "revision": revision, "image_tag": tag, "checks": {n: check for n in ("L0", "L1", "L1_agent", "related")},
          "release_gate": {"status": "pass", "evidence": forge + "/issues/7#issuecomment-99"}}
issue = "https://api.forge.example.invalid/repos/owner/project/issues/7"
receipt = {"release_gate": 1, "revision": revision, "status": "pass", "rules_version": 1, "base": "v0", "changed_issues": [1], "checked_at": "2026-11-28"}
json.dump({"body": "gate\n```json\n" + json.dumps(receipt) + "\n```\n", "issue_url": issue}, open(gate_file, "w"))
json.dump({"body": "accepted\n```json\n" + json.dumps(report) + "\n```\n", "issue_url": issue}, open(note_file, "w"))
PY
smoke_report() { # [$1=image id] [$2=layers digest]: the dev-test machine report, with the image fields when given
  python3 - "$REV" "$DTAG" "${1:-}" "${2:-}" >"$WORK/smoke.json" <<'PY'
import json, sys
revision, tag, image_id, layers = sys.argv[1:]
check = {"status": "pass", "passed": 3, "failed": 0, "skipped": 0, "soft_failed": 0}
report = {"schema": "plinth.smoke-report", "version": 1, "revision": revision, "checks": {n: check for n in ("L0", "L1", "L1_agent")}}
if image_id:
    report.update(image_tag=tag, image_id=image_id, image_layers_sha=layers)
print(json.dumps(report))
PY
  export MOCK_SMOKE="$WORK/smoke.json"
}
images() { # $1=dev id $2=prod id after load [$3=prod layer] [$4=dev release label]
  inspect_json "$1" "$REV" "$DTAG" "${4:-$RELEASE}" "$LAYER_A" "$LAYER_B" >"$MOCK_DEV_IMAGE"
  inspect_json "$2" "$REV" "$DTAG" "$RELEASE" "$LAYER_A" "${3:-$LAYER_B}" >"$MOCK_PROD_IMAGE"
}
write_record() { # [$1=notes] [$2=image id] [$3=previous tag]: the record the (mocked) server steps leave after prepare
  printf '%s\n' "tag=$DTAG" "revision=$REV" "release=$RELEASE" "image_id=${2:-$IMAGE_ID}" "image_layers_sha=$LAYERS_SHA" \
    "previous_tag=${3:-$PREV}" "manifest_lines=2" "manifest_last=$PREV $PREV_SHA 2026-10-01T00:00:00Z" \
    "app_tree_sha=sha256:$(printf '6%.0s' $(seq 64))" "runtime_env_sha=sha256:$(printf '7%.0s' $(seq 64))" "extra_compose_sha=none" \
    "log_owner=match" "legacy_missing=0" "notes=${1:-}" "prepared_at=2026-11-28T00:00:00Z" >"$MOCK_RECORD"
  cp "$MOCK_RECORD" "$MOCK_RECORD.next"
}
record_code() { shasum -a 256 "$MOCK_RECORD" | cut -c1-12; }
fresh() { : >"$MOCK_TRACE"; rm -f "$MOCK_STATE_DIR/loaded" "$MOCK_RECORD" "$MOCK_RECORD.next"; unset MOCK_PROD_PRESENT MOCK_SAVE_FAIL MOCK_LOAD_FAIL MOCK_DEV_DRIVER MOCK_SERVER_FAIL MOCK_REPORTS MOCK_PROD_MANIFEST MOCK_UNPACK_EXIT MOCK_PROD_STATE; }
line_of() { grep -n -- "$1" "$MOCK_TRACE" | head -1 | cut -d: -f1; }
prepare() { (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" prepare prod --release-version "$RELEASE" --acceptance-note 11 "$@") >"$WORK/prepare.log" 2>&1; }
LOAD="python3 /srv/prod/app.next/scripts/release-lock.py run --root /srv/prod -- docker load"

# B1. prepare: identity checks, streamed save/load, app.next, prepare phase; no build, no app/ change.
fresh; smoke_report "$IMAGE_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID"; write_record real-2d-report-not-given
prepare || { cat "$WORK/prepare.log" >&2; fail "prepare failed"; }
inspect_line=$(line_of "ssh root@dev.example.invalid docker image inspect art-ai-go-production:$DTAG")
save_line=$(line_of "ssh root@dev.example.invalid docker save art-ai-go-production:$DTAG")
steps_line=$(line_of "art-ai-release-steps.")
[ -n "$inspect_line" ] && [ -n "$save_line" ] && [ "$inspect_line" -lt "$save_line" ] && [ "$save_line" -lt "$steps_line" ] ||
  { cat "$MOCK_TRACE" >&2; fail "prepare order: dev inspect, save, server steps"; }
grep -qx "ssh root@prod.example.invalid $LOAD" "$MOCK_TRACE" && grep -qx "loaded $(printf image-bytes | shasum -a 256 | cut -d' ' -f1)" "$MOCK_TRACE" ||
  fail "the image was not streamed into docker load under the release lock"
grep -qx "unpacked $(git -C "$WORK/repo" archive "$REV" | shasum -a 256 | cut -d' ' -f1)" "$MOCK_TRACE" || fail "source not unpacked into app.next"
grep -q "ssh root@prod.example.invalid python3 /srv/prod/app/scripts/release-lock.py run --root /srv/prod -- sh -c .*rm -f /srv/prod/releases/prepared.env && printf .*/srv/prod/releases/prepared.pending && rm -rf /srv/prod/app.next && mkdir /srv/prod/app.next && tar -x -C /srv/prod/app.next'\$" "$MOCK_TRACE" ||
  { grep app.next "$MOCK_TRACE" >&2; fail "app.next is not unpacked under the running tree's lock after dropping the old record"; }
unpack_line=$(grep "sh -c .*tar -x -C /srv/prod/app.next" "$MOCK_TRACE")
case "$unpack_line" in
  *"docker inspect -f"*"prod-project-art-ai-go-1"*"/srv/prod/releases/prepared.pending"*) ;;
  *) echo "$unpack_line" >&2; fail "the unpack does not re-read the running tag under the lock or leave the marker" ;;
esac
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_PREPARE_PENDING=[0-9][0-9]* " || fail "prepare did not name its marker"
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_PHASE=prepare RELEASE_APP_DIR=/srv/prod/app.next RELEASE_IMAGE_ID=$IMAGE_ID RELEASE_IMAGE_LAYERS_SHA=$LAYERS_SHA RELEASE_PREPARE_PENDING=[0-9]* RELEASE_PREPARE_NOTES=real-2d-report-not-given RETENTION_SCRIPT=.* '$DTAG' '$REV' '/srv/prod'" ||
  { grep "release-steps" "$MOCK_TRACE" >&2; fail "server steps did not get the prepare phase with the tested tag (and the real 2D note)"; }
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_VERSION=$RELEASE" || fail "release string not passed"
! grep -q 'docker build\|mv /srv/prod/app \|xargs -r rm' "$MOCK_TRACE" || fail "prepare built, replaced app/ or pruned snapshots"
grep -q "confirm-image $(record_code)" "$WORK/prepare.log" && grep -q "本地 image ID $IMAGE_ID" "$WORK/prepare.log" || { cat "$WORK/prepare.log" >&2; fail "no confirmation card with the record code"; }
# #921: without --real-2d-report the card says the real 2D coverage was not checked, and prepare still goes through.
grep -q '风险        未给真实 2D 报告，未核对' "$WORK/prepare.log" || { cat "$WORK/prepare.log" >&2; fail "the card does not say the real 2D report was not given"; }
echo "PASS env/prepare-streams-the-tested-image"

# B1b. #921: a report that says covered adds no note; one that says not covered is the card's real 2D gap.
printf '{"real_2d": {"coverage": "covered", "original_model": "m-a", "chat_model": null, "reason": null}}' >"$WORK/real-2d-covered.json"
fresh; smoke_report "$IMAGE_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID"; write_record
prepare --real-2d-report "$WORK/real-2d-covered.json" || { cat "$WORK/prepare.log" >&2; fail "prepare with a covered real 2D report failed"; }
! grep -q 'RELEASE_PREPARE_NOTES' "$MOCK_TRACE" && ! grep -q '真实 2D' "$WORK/prepare.log" || { cat "$WORK/prepare.log" >&2; fail "a covered real 2D report still left a note or a card line"; }
printf '{"real_2d": {"coverage": "not_covered", "original_model": "m-a", "chat_model": null, "reason": "gateway_down-x"}}' >"$WORK/real-2d-gap.json"
fresh; smoke_report "$IMAGE_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID"; write_record real-2d-not-covered-gateway_down-x
prepare --real-2d-report "$WORK/real-2d-gap.json" || { cat "$WORK/prepare.log" >&2; fail "prepare with a not_covered real 2D report failed"; }
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_PREPARE_NOTES=real-2d-not-covered-gateway_down-x " || fail "the reason word was not passed as written"
grep -q '真实 2D 回归本次未覆盖：gateway_down-x，须补测' "$WORK/prepare.log" || { cat "$WORK/prepare.log" >&2; fail "the card changed the reason word"; }
echo "PASS env/prepare-real-2d-report-note"

# B2. prepare refusals: each stops before the transfer (or right after it) and never runs the server steps.
prepare_refused() { # $1=label $2=expected text, rest=prepare arguments
  local label=$1 expected=$2; shift 2
  if prepare "$@"; then fail "prepare accepted: $label"; fi
  grep -q "$expected" "$WORK/prepare.log" || { cat "$WORK/prepare.log" >&2; fail "wrong refusal for: $label"; }
  ! grep -q 'release-steps.sh\|docker build' "$MOCK_TRACE" || fail "$label reached the server steps"
}
fresh; smoke_report "$OTHER_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID"
prepare_refused "smoke report tested another image ID" "not the image its smoke report tested"
! grep -q 'docker save' "$MOCK_TRACE" || fail "ID mismatch still transferred"
fresh; smoke_report "$IMAGE_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID" "$LAYER_B" v1.9.6
prepare_refused "tested image carries another release string" "carries release v1.9.6"
fresh; images "$IMAGE_ID" "$IMAGE_ID" "$LAYER_C"
prepare_refused "loaded layers differ" "not the tested image"
fresh; images "$IMAGE_ID" "$OTHER_ID"
prepare_refused "loaded image ID differs on the same image store" "not the tested image"
fresh; images "$IMAGE_ID" "$IMAGE_ID"; MOCK_PROD_RUNNING=$DTAG
export MOCK_PROD_RUNNING
prepare_refused "tag already runs" "already runs"
! grep -q 'docker save\|app.next' "$MOCK_TRACE" || fail "running tag still transferred"
export MOCK_PROD_RUNNING=$PREV
fresh; images "$IMAGE_ID" "$IMAGE_ID"; inspect_json "$OTHER_ID" "$REV" "$DTAG" "$RELEASE" "$LAYER_A" "$LAYER_B" >"$WORK/present.json"
export MOCK_PROD_PRESENT="$WORK/present.json"
prepare_refused "prod has the tag as another image" "not overwritten"
! grep -q 'docker save\|app.next' "$MOCK_TRACE" || fail "existing tag overwritten"
fresh; images "$IMAGE_ID" "$IMAGE_ID"; export MOCK_SAVE_FAIL=1
prepare_refused "docker save broke off" "sender exit 1"
grep -q 'run `release-env.py discard prod' "$WORK/prepare.log" || fail "a broken transfer gives no discard guidance"
fresh; images "$IMAGE_ID" "$IMAGE_ID"; export MOCK_LOAD_FAIL=1
prepare_refused "docker load failed" "receiver exit 1"
fresh; images "$IMAGE_ID" "$IMAGE_ID"; write_record; sed -i.bak "s/^tag=.*/tag=$PREV/" "$MOCK_RECORD"
prepare_refused "the running release is not finished" "finish"
! grep -q 'app.next\|docker save' "$MOCK_TRACE" && [ -f "$MOCK_RECORD" ] || fail "an unfinished release was overwritten"
fresh; images "$IMAGE_ID" "$IMAGE_ID"; export MOCK_UNPACK_EXIT=3
prepare_refused "the lock found the running release unfinished" "请先 finish"
fresh; images "$IMAGE_ID" "$IMAGE_ID"
if (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" prepare dev-test --release-version "$RELEASE") >"$WORK/prepare.log" 2>&1; then
  fail "prepare ran for dev-test"
fi
[ ! -s "$MOCK_TRACE" ] || fail "prepare for dev-test contacted a host"
echo "PASS env/prepare-refusals"

# B2b (#743). The provider key check: read-only before the card, a failure refuses before anything moves,
#      prepare writes the prod report and never aligns (not even with the local opt-in).
keys_modes() { grep -o 'bash -s -- --mode [a-z]*' "$MOCK_TRACE" | awk '{print $NF}' | tr '\n' ' '; }
fresh; smoke_report "$IMAGE_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID"; export MOCK_KEYS="PROVIDER-KEYS status=fail reason=keys-differ"
prepare_refused "the provider key check failed" "provider key check failed (keys-differ)"
! grep -q 'docker save\|app.next\|docker load' "$MOCK_TRACE" || fail "a failed key check still transferred"
grep -q "ssh root@prod.example.invalid mkdir -p /srv/prod/production/reports && cat > /srv/prod/production/reports/provider-keys-$REV.json" "$MOCK_TRACE" ||
  { cat "$MOCK_TRACE" >&2; fail "prepare did not leave the prod key report"; }
[ "$(keys_modes)" = "check " ] || fail "prepare ran the key check as $(keys_modes)"
unset MOCK_KEYS
fresh; smoke_report "$IMAGE_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID"; write_record
prepare || { cat "$WORK/prepare.log" >&2; fail "prepare with a passing key check"; }
keys_line=$(line_of 'bash -s -- --mode'); save_line=$(line_of "docker save")
[ -n "$keys_line" ] && [ "$keys_line" -lt "$save_line" ] || fail "the key check did not run before the transfer"
grep -q '密钥检查' "$WORK/prepare.log" || fail "the card does not report the key check"
! grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q RELEASE_ALIGN_PROVIDER_KEYS || fail "prepare asked the server to align"
cp "$ART_AI_ENVIRONMENTS_FILE" "$WORK/environments.plain.json"
python3 - "$ART_AI_ENVIRONMENTS_FILE" <<'PY'
import json, sys
document = json.load(open(sys.argv[1]))
document["environments"]["prod"]["provider_keys"] = {"align_to_chat": True}
json.dump(document, open(sys.argv[1], "w"))
PY
fresh; smoke_report "$IMAGE_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID"; write_record
export MOCK_KEYS="PROVIDER-KEYS status=pass would_align=GEMINI_API_KEY"
prepare || { cat "$WORK/prepare.log" >&2; fail "prepare with the opt-in"; }
[ "$(keys_modes)" = "plan " ] && ! grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q RELEASE_ALIGN_PROVIDER_KEYS ||
  fail "prepare with the opt-in did more than plan"
grep -q '密钥对齐.*GEMINI_API_KEY' "$WORK/prepare.log" || fail "the card does not say what activate will align"
cp "$WORK/environments.plain.json" "$ART_AI_ENVIRONMENTS_FILE"; unset MOCK_KEYS
echo "PASS env/prepare-key-check-read-only-before-the-card"

# B3. An old smoke report without image fields: warned and written into the card.
fresh; smoke_report; images "$IMAGE_ID" "$IMAGE_ID"
write_record real-2d-report-not-given,smoke-report-without-image-id
prepare || { cat "$WORK/prepare.log" >&2; fail "prepare with an old report failed"; }
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_IMAGE_ID=$IMAGE_ID .*RELEASE_PREPARE_NOTES=real-2d-report-not-given,smoke-report-without-image-id" ||
  fail "notes or the loaded ID not passed"
grep -q 'WARNING: the dev-test smoke report' "$WORK/prepare.log" && grep -q '旧版（version 1）报告，没有记录镜像身份' "$WORK/prepare.log" ||
  fail "card lacks the warning"
echo "PASS env/prepare-old-report-warns"

# B3b. #742: two image stores (the image ID cannot be compared): prepare refuses, nothing is transferred or written.
fresh; smoke_report "$IMAGE_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID"; export MOCK_DEV_DRIVER=vfs
prepare_refused "image stores differ" "different image\|image store.*cannot be compared"
! grep -q 'docker save\|docker load\|tar -x -C /srv/prod/app.next' "$MOCK_TRACE" || fail "differing image stores still transferred or unpacked"
unset MOCK_DEV_DRIVER
echo "PASS env/prepare-refuses-image-stores-that-differ"

# B4. discard: from the record, or by name; never the running release.
fresh; write_record
(cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" discard prod) >"$WORK/discard.log" 2>&1 || { cat "$WORK/discard.log" >&2; fail "discard failed"; }
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_PHASE=discard RETENTION_SCRIPT=.* '$DTAG' '$REV' '/srv/prod'" || fail "discard phase not passed"
! grep -q 'xargs -r rm\|docker build' "$MOCK_TRACE" || fail "discard pruned or built"
fresh
if (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" discard prod) >"$WORK/discard.log" 2>&1; then fail "discard ran without a record or a name"; fi
fresh; export MOCK_PROD_RUNNING=$DTAG
if (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" discard prod --tag "$DTAG" --revision "$REV") >"$WORK/discard.log" 2>&1; then
  fail "discard accepted the running release"
fi
! grep -q 'release-steps.sh' "$MOCK_TRACE" || fail "discard of the running release reached the server"
export MOCK_PROD_RUNNING=$PREV
discard() { (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" discard prod "$@") >"$WORK/discard.log" 2>&1; }
fresh; export MOCK_PROD_MANIFEST="$PREV_LINE
$DTAG $REV 2026-11-20T00:00:00Z"
if discard --tag "$DTAG" --revision "$REV"; then fail "discard accepted a successful release"; fi
grep -q '回 dev-test 出新 tag' "$WORK/discard.log" && ! grep -q 'release-steps' "$MOCK_TRACE" || { cat "$WORK/discard.log" >&2; fail "manual rollback after success"; }
unset MOCK_PROD_MANIFEST
fresh; write_record
discard --i-have-recovered || { cat "$WORK/discard.log" >&2; fail "discard --i-have-recovered"; }
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_PHASE=discard RELEASE_DISCARD_RECOVERED=1 " || fail "the recovery flag was not passed"
fresh; write_record
discard --tag "${REV:0:7}-20261101T000000Z" --revision "$REV" || { cat "$WORK/discard.log" >&2; fail "discard by name with another record"; }
echo "PASS env/discard"

# B5. activate: without --confirm-image only the card (read-only, exit 2); a wrong code is refused;
#     the right one runs the activate phase and then prunes app.prev-* like a release.
activate() { (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" activate prod "$@") >"$WORK/activate.log" 2>&1; }
read_only() { ! grep -q 'release-steps.sh\|^scp\|docker load\|docker save\|xargs' "$MOCK_TRACE" || fail "$1 changed the host"; }
fresh; write_record log-owner-mismatch
set +e; activate; code=$?; set -e
[ "$code" = 2 ] || { cat "$WORK/activate.log" >&2; fail "activate without confirmation exited $code, not 2"; }
read_only "activate without confirmation"
grep -q "confirm-image $(record_code)" "$WORK/activate.log" && grep -q '回退方案' "$WORK/activate.log" &&
  grep -q '只能前滚' "$WORK/activate.log" && grep -q '日志目录属主' "$WORK/activate.log" || fail "card content"
fresh; write_record
set +e; activate --confirm-image "${OTHER_ID:7:12}"; code=$?; set -e
[ "$code" = 1 ] && grep -q 'refused: .*confirm' "$WORK/activate.log" || { cat "$WORK/activate.log" >&2; fail "wrong confirmation accepted"; }
read_only "a wrong confirmation"
fresh; write_record; export MOCK_PROD_RUNNING=3333333-20261101T000000Z
set +e; activate --confirm-image "$(record_code)"; code=$?; set -e
[ "$code" = 1 ] || fail "activate accepted a changed running release"
read_only "a changed running release"
export MOCK_PROD_RUNNING=$PREV
fresh; write_record
set +e; activate --confirm-image "${IMAGE_ID:7:12}"; code=$?; set -e
[ "$code" = 1 ] || fail "the image-ID code still activates"
read_only "the image-ID code"
fresh; write_record
activate --confirm-image "$(record_code)" || { cat "$WORK/activate.log" >&2; fail "activate failed"; }
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_PREPARED_SHA=sha256:$(shasum -a 256 "$MOCK_RECORD" | cut -d' ' -f1)" ||
  fail "activate did not pass the approved record digest"
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_PHASE=activate RELEASE_APP_DIR=/srv/prod/app.next RELEASE_IMAGE_ID=$IMAGE_ID RELEASE_IMAGE_LAYERS_SHA=$LAYERS_SHA RELEASE_PREPARED_SHA=sha256:[0-9a-f]* RETENTION_SCRIPT=.* '$DTAG' '$REV' '/srv/prod'" ||
  { grep release-steps "$MOCK_TRACE" >&2; fail "activate phase not passed"; }
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_VERSION=$RELEASE" || fail "activate lost the release string"
steps_line=$(line_of "art-ai-release-steps."); prune_line=$(line_of "xargs -r rm")
[ -n "$prune_line" ] && [ "$steps_line" -lt "$prune_line" ] || fail "activate did not prune app.prev-* after success"
! grep -q 'docker build\|docker save\|docker load\|mv /srv/prod/app ' "$MOCK_TRACE" || fail "activate built, transferred or synced the source"
grep -q 'finish' "$WORK/activate.log" || fail "activate does not point at finish"
# #743: a failed key check shows no card; with the opt-in the card names the variables, and only the confirmed
# activate passes RELEASE_ALIGN_PROVIDER_KEYS=1 (the default sequence never carries it).
! grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q RELEASE_ALIGN_PROVIDER_KEYS || fail "activate without the opt-in asked to align"
fresh; write_record; export MOCK_KEYS="PROVIDER-KEYS status=fail reason=gateway-rejected"
set +e; activate; code=$?; set -e
[ "$code" = 1 ] && grep -q 'gateway-rejected' "$WORK/activate.log" && ! grep -q '激活确认卡' "$WORK/activate.log" ||
  { cat "$WORK/activate.log" >&2; fail "a failed key check still showed the card"; }
read_only "a failed key check"
cp "$ART_AI_ENVIRONMENTS_FILE" "$WORK/environments.plain.json"
python3 - "$ART_AI_ENVIRONMENTS_FILE" <<'PY'
import json, sys
document = json.load(open(sys.argv[1]))
document["environments"]["prod"]["provider_keys"] = {"align_to_chat": True}
json.dump(document, open(sys.argv[1], "w"))
PY
fresh; write_record; export MOCK_KEYS="PROVIDER-KEYS status=pass would_align=GEMINI_API_KEY,OPENAI_API_KEY"
set +e; activate; code=$?; set -e
[ "$code" = 2 ] && grep -q '密钥对齐.*GEMINI_API_KEY、OPENAI_API_KEY' "$WORK/activate.log" || { cat "$WORK/activate.log" >&2; fail "the card lacks the alignment"; }
read_only "the card with an alignment"
grep -q 'bash [^ ]*/app.next/scripts/smoke/check-provider-keys.sh --mode plan ' "$MOCK_TRACE" && ! grep -q -- '--mode align' "$MOCK_TRACE" ||
  fail "the card did not plan with the prepared tree's script, or aligned before the confirmation"
fresh; write_record
activate --confirm-image "$(record_code)" || { cat "$WORK/activate.log" >&2; fail "activate with the alignment"; }
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_PREPARED_SHA=sha256:[0-9a-f]* RELEASE_ALIGN_PROVIDER_KEYS=1 " ||
  fail "the confirmed activate did not pass the alignment word"
! grep -q -- '--mode align' "$MOCK_TRACE" || fail "the local entry aligned prod itself"
grep -q 'bash [^ ]*/app/scripts/smoke/check-provider-keys.sh --mode check ' "$MOCK_TRACE" &&
  grep -q 'cat > [^ ]*/production/reports/provider-keys-[0-9a-f]*\.json' "$MOCK_TRACE" ||
  fail "the activated tree did not check again and write the key report"
cp "$WORK/environments.plain.json" "$ART_AI_ENVIRONMENTS_FILE"; unset MOCK_KEYS
# F1: a later prepare (even one that failed in the preflight) drops the approved record at once.
fresh; write_record; code1=$(record_code); smoke_report "$IMAGE_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID"
export MOCK_SERVER_FAIL=1
if prepare; then fail "the failing second prepare passed"; fi
unset MOCK_SERVER_FAIL; : >"$MOCK_TRACE"
set +e; activate --confirm-image "$code1"; code=$?; set -e
[ "$code" = 1 ] && [ ! -f "$MOCK_RECORD" ] || { cat "$WORK/activate.log" >&2; fail "an approval survived a later prepare"; }
read_only "an approval after a later prepare"
# F1: approved over A, prod then runs B and T is prepared again: the old code no longer matches.
fresh; write_record; code1=$(record_code); write_record "" "" 3333333-20261101T000000Z
export MOCK_PROD_RUNNING=3333333-20261101T000000Z
set +e; activate --confirm-image "$code1"; code=$?; set -e
[ "$code" = 1 ] && grep -q 'confirm' "$WORK/activate.log" || { cat "$WORK/activate.log" >&2; fail "an old code matched a new preparation"; }
read_only "an old code"
export MOCK_PROD_RUNNING=$PREV
# F2: the failure hint follows the stage of the failure report.
hint() { # $1=stage or "" $2=expected text [$3=report utc] [$4=container running state]
  fresh; write_record; export MOCK_SERVER_FAIL=1 MOCK_PROD_STATE="${4:-true}"
  if [ -n "$1" ]; then
    printf '%s\n' "tag=$DTAG sha=$REV stage=$1 previous_image_tag=$PREV" "utc=${3:-2026-11-29T00:00:00Z}" >"$WORK/reports.txt"
    export MOCK_REPORTS="$WORK/reports.txt"
  fi
  set +e; activate --confirm-image "$(record_code)"; code=$?; set -e
  [ "$code" = 1 ] && grep -q "$2" "$WORK/activate.log" || { cat "$WORK/activate.log" >&2; fail "failure hint for '${1:-none}'"; }
}
hint rollback-also-unhealthy '先人工恢复'
grep -q 'i-have-recovered' "$WORK/activate.log" || fail "the hint does not name --i-have-recovered"
hint backup-restore-failed '先人工恢复'
hint unhealthy-after-up '已健康恢复'
hint "" '没有找到'
hint unhealthy-after-up '没有找到' 2026-01-01T00:00:00Z
hint unhealthy-after-up '先人工恢复' 2026-11-29T00:00:00Z false
unset MOCK_SERVER_FAIL MOCK_REPORTS MOCK_PROD_STATE
echo "PASS env/activate-needs-the-confirmation"

# B6. finish: only for the running prepared release; it is its own explicit step.
fresh; write_record; export MOCK_PROD_RUNNING=$DTAG
(cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" finish prod) >"$WORK/finish.log" 2>&1 || { cat "$WORK/finish.log" >&2; fail "finish failed"; }
grep "art-ai-release-steps." "$MOCK_TRACE" | grep -q "RELEASE_PHASE=finish RETENTION_SCRIPT=.* '$DTAG' '$REV' '/srv/prod'" || fail "finish phase not passed"
! grep -q 'xargs -r rm' "$MOCK_TRACE" || fail "finish pruned snapshots"
fresh; write_record; export MOCK_PROD_RUNNING=$PREV
if (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" finish prod) >"$WORK/finish.log" 2>&1; then fail "finish accepted a release that does not run"; fi
read_only "finish of a release that does not run"
echo "PASS env/finish"

# B7. #733: the old one-step entry is refused (also with --build-on-host and while a prepared release waits); it
# contacts no host and points to prepare/activate.
fresh; write_record
for flags in "" "--build-on-host"; do
  # shellcheck disable=SC2086
  if (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" release prod $flags --acceptance-note 11) >"$WORK/release.log" 2>&1; then
    fail "release prod ran in one step ($flags)"
  fi
  grep -q 'prepare prod.*activate prod --confirm-image' "$WORK/release.log" && ! grep -q 'release-steps\|^scp\|^ssh' "$MOCK_TRACE" ||
    { cat "$WORK/release.log" >&2; fail "the old entry contacted a host or gave no pointer ($flags)"; }
done
echo "PASS env/one-step-entry-refused"

echo 'release prepare contract passed'
