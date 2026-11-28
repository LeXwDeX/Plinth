#!/usr/bin/env bash
# Offline contract tests of the prod prepare / activate / finish / discard entries (#733).
# No real SSH, Docker, forge or server is used: ssh/scp/gh/docker/curl are PATH mocks that
# record calls, and hosts are placeholders. A mock proves the command sequence and the refusal
# points only; it does not prove that a real docker save/load keeps the image ID, how long a
# transfer takes, or whether moving app.next into app recreates a container.
#
#   bash scripts/smoke/test-release-prepare.sh            run every case
#   RECORD_BASELINE=1 bash scripts/smoke/test-release-prepare.sh   print the default server traces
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
      *'id -u artai'*) echo "${S_RUN_IDS:-100 101}" ;;
      *write-check*) echo "run write-check" >>"$S_TRACE" ;;
      *) exit 1 ;;
    esac ;;
  image)
    echo "image $*" >>"$S_TRACE"
    [ "$2" = inspect ] || exit 1
    file="$S_IMAGES/${3##*:}"
    [ -f "$file" ] && cat "$file" || exit 1 ;;
  inspect)
    case "$*" in *Health.Status*) echo "inspect-health ${*: -1}" >>"$S_TRACE"; echo healthy; exit 0 ;; esac
    [ "${S_CONTAINERS:-0}" = 1 ] || exit 1
    running=$(cat "$S_STATE")
    [ "$running" != stopped ] || running=$(cat "$S_STATE.last")
    case "$*" in
      *Mounts*) ;;
      *revision*) echo "art-ai-go-production:$running ${S_RUNNING_REVISION:-}" ;;
      *) echo "art-ai-go-production:$running" ;;
    esac ;;
  rmi | rm) echo "$*" >>"$S_TRACE"; [ "${S_RMI_FAIL:-0}" = 0 ] || exit 1 ;;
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
cat >"$SERVER/bin/tar" <<'MOCK'
#!/usr/bin/env bash
echo "tar $*" >>"$S_TRACE"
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
import os, sys
open(os.environ["S_TRACE"], "a").write("backup-retention " + " ".join(sys.argv[1:]) + "\n")
if os.environ.get("S_BACKUP_RETENTION_FAIL") == "1":
    raise SystemExit(1)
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
  env PATH="$SERVER/bin:$PATH" RETENTION_SCRIPT="$root/retention.py" "$@" \
    bash "$SCRIPTS/release-server-steps.sh" "$tag" "$SHA" "$root" >"$root/out.log" 2>&1
  RESULT=$?
  set -e
}
normalized() { sed "s#$1#ROOT#g" "$S_TRACE"; }
export S_TRACE="$WORK/server-trace" S_STATE="$WORK/server-state" S_IMAGES="$SERVER/images"
SHARED=(RELEASE_COMPOSE_PROJECT=dev_project RELEASE_PROTECT_PROJECTS=other_project)
STABLE=(RELEASE_COMPOSE_PROJECT=prod-project RELEASE_SINGLE_STACK=1 RELEASE_IMAGE_KEEP=1 RELEASE_ALLOW_BOOTSTRAP=1
  RELEASE_BACKUP_SCOPE=full RELEASE_BACKUP_KEEP=1)
running() { echo "$1" >"$S_STATE"; echo "$1" >"$S_STATE.last"; }

# A0. The default server sequences, recorded from the steps before #733, stay byte for byte.
baseline() { # $1=label; prints the normalized trace of one default scenario
  local root
  case "$1" in
    shared)
      root=$(new_root "base-shared"); running previous
      run_steps "$root" candidate S_CONTAINERS=1 "${SHARED[@]}" ;;
    stable)
      root=$(new_root "base-stable"); running previous
      printf 'services: {}\n' >"$root/production/compose.network.yml"
      run_steps "$root" candidate S_CONTAINERS=1 "${STABLE[@]}" GO_WEB_BIND_IP=127.0.0.9 \
        "GO_PROD_DB_DIR=$root/production/data" "GO_LEGACY_INPUT_ASSETS_DIR=$root/production/legacy-assets" \
        "RELEASE_EXTRA_COMPOSE_FILE=$root/production/compose.network.yml" RELEASE_BUILD_NETWORK=host RELEASE_VERSION=v1.9.6 ;;
    rollback)
      root=$(new_root "base-rollback"); running previous
      run_steps "$root" candidate S_CONTAINERS=1 S_UNHEALTHY=1 "${STABLE[@]}" ;;
  esac
  echo "result=$RESULT"
  normalized "$root"
}
if [ "${RECORD_BASELINE:-0}" = 1 ]; then
  for label in shared stable rollback; do echo "== $label"; baseline "$label"; done
  exit 0
fi
for label in shared stable rollback; do echo "== $label"; baseline "$label"; done >"$WORK/baseline.txt"
diff -u "$SCRIPTS/smoke/fixtures/release-server-default-traces.txt" "$WORK/baseline.txt" || fail "default server sequences changed"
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
}
prepared_root() { # $1=name; a running prod stack with app.next and the loaded image, not yet prepared
  local root
  root=$(new_root "$1"); with_next "$root"; manifest "$root"; running "$PREV"
  image_file "$IMAGE_ID" "$SHA" "$TAG" "$RELEASE" "$LAYER_A" "$LAYER_B"
  printf '%s\n' "$root"
}
no_service_change() { # $1=label: nothing stopped, started, built or archived
  ! grep -q '^build\|^compose\|^tar\|^backup-retention\|^retention' "$S_TRACE" || { cat "$S_TRACE" >&2; fail "$1 changed the service"; }
}
record_value() { sed -n "s/^$2=//p" "$1/releases/prepared.env"; }

# A1. prepare: no build, no stop, nothing replaced; the record names the image and the running release.
root=$(prepared_root prepare)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 $(phase_env "$root" prepare) RELEASE_PREPARE_NOTES=smoke-report-without-image-id
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "prepare failed"; }
no_service_change prepare
grep -q "^image image inspect art-ai-go-production:$TAG" "$S_TRACE" || fail "prepare did not inspect the loaded image"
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
  [ "$(record_value "$root" notes)" = smoke-report-without-image-id,log-owner-mismatch ] || { cat "$root/releases/prepared.env" >&2; fail "prepared record"; }
python3 - "$root/releases/prepared.env" "$SCRIPTS/release-promotion.py" <<'PY' || fail "the record does not parse"
import importlib.util, sys
spec = importlib.util.spec_from_file_location("p", sys.argv[2]); p = importlib.util.module_from_spec(spec); spec.loader.exec_module(p)
p.prepared_record(open(sys.argv[1]).read())
PY
[ "$(python3 -c 'import os,sys;print(oct(os.stat(sys.argv[1]).st_mode)[-3:])' "$root/releases/prepared.env")" = 600 ] || fail "record mode"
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
drift_refused "missing record" "no prepared release"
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
done
root=$(activated_root rollback-stop)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" S_STOP_FAIL=1 $(phase_env "$root" activate)
[ "$RESULT" = 1 ] && [ "$(cat "$S_STATE")" = "$PREV" ] && grep -q 'previous service restored' "$root/out.log" ||
  { cat "$root/out.log" >&2; fail "stop failure through activate"; }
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
echo "PASS server/finish"

# A7. discard: keeps evidence, removes app.next, the record and the loaded image; never the running one.
root=$(activated_root discard)
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "discard failed"; }
[ ! -e "$root/app.next" ] && [ ! -e "$root/releases/prepared.env" ] || fail "discard kept app.next or the record"
grep -qx "rmi art-ai-go-production:$TAG" "$S_TRACE" || fail "discard did not remove the loaded image"
grep -q "^tag=$TAG " "$root/production/reports/release-failures/$TAG-discarded.txt" || fail "discard left no evidence"
no_service_change discard
root=$(activated_root discard-failed-activation)
# shellcheck disable=SC2046
run_steps "$root" "$TAG" S_CONTAINERS=1 S_CANDIDATE="$TAG" S_UNHEALTHY=1 $(phase_env "$root" activate)
[ "$RESULT" = 1 ] && [ -d "$root/backups/release-$TAG" ] || fail "failed activation left no snapshot"
run_steps "$root" "$TAG" S_CONTAINERS=1 "${STABLE[@]}" RELEASE_PHASE=discard
[ "$RESULT" = 0 ] || { cat "$root/out.log" >&2; fail "discard after a failed activation failed"; }
grep -qx "backup-retention --root $root --project prod-project --discard-tag $TAG --apply" "$S_TRACE" || fail "discard did not remove the failed snapshot through the retention helper"
discard_line=$(grep -n "discard-tag" "$S_TRACE" | cut -d: -f1)
[ -f "$root/production/reports/release-failures/$TAG-discarded.txt" ] && [ -n "$discard_line" ] || fail "discard evidence"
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
  *'-- docker load')
    echo "loaded $(shasum -a 256 | cut -d' ' -f1)" >>"$MOCK_TRACE"
    [ "${MOCK_LOAD_FAIL:-0}" = 0 ] || exit 1
    touch "$MOCK_STATE_DIR/loaded" ;;
  *'tar -x -C '*'app.next'*) echo "unpacked $(shasum -a 256 | cut -d' ' -f1)" >>"$MOCK_TRACE" ;;
  *':test -f '*smoke-*) [ -n "${MOCK_SMOKE:-}" ] || exit 1 ;;
  *':test -f '*prepared.env) [ -f "$MOCK_RECORD" ] || exit 1 ;;
  *':cat '*smoke-*) cat "$MOCK_SMOKE" ;;
  *':cat '*prepared.env) cat "$MOCK_RECORD" ;;
  *':cat '*manifest.txt) printf '%s\n' "$MOCK_MANIFEST" ;;
  *":docker info --format '{{.Driver}}'")
    case "$host" in *dev*) echo "${MOCK_DEV_DRIVER:-overlayfs}" ;; *) echo "${MOCK_PROD_DRIVER:-overlayfs}" ;; esac ;;
  *':docker inspect -f '*revision*) printf '%s\n' "$MOCK_REVISION" ;;
  *":docker inspect -f '{{.Config.Image}}'"*) printf 'art-ai-go-production:%s\n' "$MOCK_PROD_RUNNING" ;;
  root@dev*':docker save '*) printf 'image-bytes'; [ "${MOCK_SAVE_FAIL:-0}" = 0 ] || exit 1 ;;
  root@dev*':docker image inspect '*) cat "$MOCK_DEV_IMAGE" ;;
  root@prod*':docker image inspect '*)
    if [ -f "$MOCK_STATE_DIR/loaded" ]; then cat "$MOCK_PROD_IMAGE"; elif [ -n "${MOCK_PROD_PRESENT:-}" ]; then cat "$MOCK_PROD_PRESENT"; fi ;;
  *'python3 - '*) cat >/dev/null; printf '{}\n' ;;
  *'release-steps.sh'*) [ "${MOCK_SERVER_FAIL:-0}" = 0 ] || exit 1 ;;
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
  MOCK_DEV_IMAGE="$WORK/dev-image.json" MOCK_PROD_IMAGE="$WORK/prod-image.json"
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
write_record() { # [$1=notes] [$2=image id]: the record the (mocked) server steps leave after prepare
  printf '%s\n' "tag=$DTAG" "revision=$REV" "release=$RELEASE" "image_id=${2:-$IMAGE_ID}" "image_layers_sha=$LAYERS_SHA" \
    "previous_tag=$PREV" "manifest_lines=2" "manifest_last=$PREV $PREV_SHA 2026-10-01T00:00:00Z" "log_owner=match" \
    "legacy_missing=0" "notes=${1:-}" "prepared_at=2026-11-28T00:00:00Z" >"$MOCK_RECORD"
}
fresh() { : >"$MOCK_TRACE"; rm -f "$MOCK_STATE_DIR/loaded" "$MOCK_RECORD"; unset MOCK_PROD_PRESENT MOCK_SAVE_FAIL MOCK_LOAD_FAIL MOCK_DEV_DRIVER; }
line_of() { grep -n -- "$1" "$MOCK_TRACE" | head -1 | cut -d: -f1; }
prepare() { (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" prepare prod --release-version "$RELEASE" --acceptance-note 11 "$@") >"$WORK/prepare.log" 2>&1; }
LOAD="python3 /srv/prod/app.next/scripts/release-lock.py run --root /srv/prod -- docker load"

# B1. prepare: identity checks, streamed save/load, app.next, prepare phase; no build, no app/ change.
fresh; smoke_report "$IMAGE_ID" "$LAYERS_SHA"; images "$IMAGE_ID" "$IMAGE_ID"; write_record
prepare || { cat "$WORK/prepare.log" >&2; fail "prepare failed"; }
inspect_line=$(line_of "ssh root@dev.example.invalid docker image inspect art-ai-go-production:$DTAG")
save_line=$(line_of "ssh root@dev.example.invalid docker save art-ai-go-production:$DTAG")
steps_line=$(line_of "art-ai-release-steps.sh")
[ -n "$inspect_line" ] && [ -n "$save_line" ] && [ "$inspect_line" -lt "$save_line" ] && [ "$save_line" -lt "$steps_line" ] ||
  { cat "$MOCK_TRACE" >&2; fail "prepare order: dev inspect, save, server steps"; }
grep -qx "ssh root@prod.example.invalid $LOAD" "$MOCK_TRACE" && grep -qx "loaded $(printf image-bytes | shasum -a 256 | cut -d' ' -f1)" "$MOCK_TRACE" ||
  fail "the image was not streamed into docker load under the release lock"
grep -qx "unpacked $(git -C "$WORK/repo" archive "$REV" | shasum -a 256 | cut -d' ' -f1)" "$MOCK_TRACE" || fail "source not unpacked into app.next"
grep -q "ssh root@prod.example.invalid python3 /srv/prod/app/scripts/release-lock.py run --root /srv/prod -- sh -c 'rm -rf /srv/prod/app.next && mkdir /srv/prod/app.next && tar -x -C /srv/prod/app.next'" "$MOCK_TRACE" ||
  fail "app.next is not unpacked under the running tree's lock"
grep "art-ai-release-steps.sh" "$MOCK_TRACE" | grep -q "RELEASE_PHASE=prepare RELEASE_APP_DIR=/srv/prod/app.next RELEASE_IMAGE_ID=$IMAGE_ID RELEASE_IMAGE_LAYERS_SHA=$LAYERS_SHA RETENTION_SCRIPT=.* '$DTAG' '$REV' '/srv/prod'" ||
  { grep "release-steps" "$MOCK_TRACE" >&2; fail "server steps did not get the prepare phase with the tested tag"; }
grep "art-ai-release-steps.sh" "$MOCK_TRACE" | grep -q "RELEASE_VERSION=$RELEASE" || fail "release string not passed"
! grep -q 'docker build\|mv /srv/prod/app \|xargs -r rm\|RELEASE_PREPARE_NOTES' "$MOCK_TRACE" || fail "prepare built, replaced app/, pruned snapshots or added notes"
grep -q "confirm-image ${IMAGE_ID:7:12}" "$WORK/prepare.log" && grep -q "本地 image ID $IMAGE_ID" "$WORK/prepare.log" || fail "no confirmation card"
echo "PASS env/prepare-streams-the-tested-image"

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
fresh; images "$IMAGE_ID" "$IMAGE_ID"
if (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" prepare dev-test --release-version "$RELEASE") >"$WORK/prepare.log" 2>&1; then
  fail "prepare ran for dev-test"
fi
[ ! -s "$MOCK_TRACE" ] || fail "prepare for dev-test contacted a host"
echo "PASS env/prepare-refusals"

# B3. An old smoke report without image fields, or two image stores: warned and written into the card.
fresh; smoke_report; images "$IMAGE_ID" "$OTHER_ID"; export MOCK_DEV_DRIVER=vfs
write_record smoke-report-without-image-id,image-id-not-comparable "$OTHER_ID"
prepare || { cat "$WORK/prepare.log" >&2; fail "prepare with an old report failed"; }
grep "art-ai-release-steps.sh" "$MOCK_TRACE" | grep -q "RELEASE_IMAGE_ID=$OTHER_ID .*RELEASE_PREPARE_NOTES=smoke-report-without-image-id,image-id-not-comparable" ||
  fail "notes or the loaded ID not passed"
grep -q 'WARNING: the dev-test smoke report' "$WORK/prepare.log" && grep -q '冒烟报告没有记录镜像身份' "$WORK/prepare.log" &&
  grep -q 'image ID 不可比' "$WORK/prepare.log" || fail "card lacks the warnings"
echo "PASS env/prepare-old-report-and-other-store-warn"

# B4. discard: from the record, or by name; never the running release.
fresh; write_record
(cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" discard prod) >"$WORK/discard.log" 2>&1 || { cat "$WORK/discard.log" >&2; fail "discard failed"; }
grep "art-ai-release-steps.sh" "$MOCK_TRACE" | grep -q "RELEASE_PHASE=discard RETENTION_SCRIPT=.* '$DTAG' '$REV' '/srv/prod'" || fail "discard phase not passed"
! grep -q 'xargs -r rm\|docker build' "$MOCK_TRACE" || fail "discard pruned or built"
fresh
if (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" discard prod) >"$WORK/discard.log" 2>&1; then fail "discard ran without a record or a name"; fi
fresh; export MOCK_PROD_RUNNING=$DTAG
if (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" discard prod --tag "$DTAG" --revision "$REV") >"$WORK/discard.log" 2>&1; then
  fail "discard accepted the running release"
fi
! grep -q 'release-steps.sh' "$MOCK_TRACE" || fail "discard of the running release reached the server"
export MOCK_PROD_RUNNING=$PREV
echo "PASS env/discard"

# B5. activate: without --confirm-image only the card (read-only, exit 2); a wrong code is refused;
#     the right one runs the activate phase and then prunes app.prev-* like a release.
activate() { (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" activate prod "$@") >"$WORK/activate.log" 2>&1; }
read_only() { ! grep -q 'release-steps.sh\|^scp\|docker load\|docker save\|xargs' "$MOCK_TRACE" || fail "$1 changed the host"; }
fresh; write_record log-owner-mismatch
set +e; activate; code=$?; set -e
[ "$code" = 2 ] || { cat "$WORK/activate.log" >&2; fail "activate without confirmation exited $code, not 2"; }
read_only "activate without confirmation"
grep -q "confirm-image ${IMAGE_ID:7:12}" "$WORK/activate.log" && grep -q '回退方案' "$WORK/activate.log" &&
  grep -q '只能前滚' "$WORK/activate.log" && grep -q '日志目录属主' "$WORK/activate.log" || fail "card content"
fresh; write_record
set +e; activate --confirm-image "${OTHER_ID:7:12}"; code=$?; set -e
[ "$code" = 1 ] && grep -q 'refused: .*confirm' "$WORK/activate.log" || { cat "$WORK/activate.log" >&2; fail "wrong confirmation accepted"; }
read_only "a wrong confirmation"
fresh; write_record; export MOCK_PROD_RUNNING=3333333-20261101T000000Z
set +e; activate --confirm-image "${IMAGE_ID:7:12}"; code=$?; set -e
[ "$code" = 1 ] || fail "activate accepted a changed running release"
read_only "a changed running release"
export MOCK_PROD_RUNNING=$PREV
fresh; write_record
activate --confirm-image "${IMAGE_ID:7:12}" || { cat "$WORK/activate.log" >&2; fail "activate failed"; }
grep "art-ai-release-steps.sh" "$MOCK_TRACE" | grep -q "RELEASE_PHASE=activate RELEASE_APP_DIR=/srv/prod/app.next RELEASE_IMAGE_ID=$IMAGE_ID RELEASE_IMAGE_LAYERS_SHA=$LAYERS_SHA RETENTION_SCRIPT=.* '$DTAG' '$REV' '/srv/prod'" ||
  { grep release-steps "$MOCK_TRACE" >&2; fail "activate phase not passed"; }
grep "art-ai-release-steps.sh" "$MOCK_TRACE" | grep -q "RELEASE_VERSION=$RELEASE" || fail "activate lost the release string"
steps_line=$(line_of "art-ai-release-steps.sh"); prune_line=$(line_of "xargs -r rm")
[ -n "$prune_line" ] && [ "$steps_line" -lt "$prune_line" ] || fail "activate did not prune app.prev-* after success"
! grep -q 'docker build\|docker save\|docker load\|mv /srv/prod/app ' "$MOCK_TRACE" || fail "activate built, transferred or synced the source"
grep -q 'finish' "$WORK/activate.log" || fail "activate does not point at finish"
echo "PASS env/activate-needs-the-confirmation"

# B6. finish: only for the running prepared release; it is its own explicit step.
fresh; write_record; export MOCK_PROD_RUNNING=$DTAG
(cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" finish prod) >"$WORK/finish.log" 2>&1 || { cat "$WORK/finish.log" >&2; fail "finish failed"; }
grep "art-ai-release-steps.sh" "$MOCK_TRACE" | grep -q "RELEASE_PHASE=finish RETENTION_SCRIPT=.* '$DTAG' '$REV' '/srv/prod'" || fail "finish phase not passed"
! grep -q 'xargs -r rm' "$MOCK_TRACE" || fail "finish pruned snapshots"
fresh; write_record; export MOCK_PROD_RUNNING=$PREV
if (cd "$WORK/repo" && python3 "$SCRIPTS/release-env.py" finish prod) >"$WORK/finish.log" 2>&1; then fail "finish accepted a release that does not run"; fi
read_only "finish of a release that does not run"
echo "PASS env/finish"

echo 'release prepare contract passed'
