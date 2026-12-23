#!/usr/bin/env bash
# AGT-12 发布服务器段（在目标主机上执行）：构建 → 预检 → 停机窗口（记录旧
# 镜像标签 + 一致性备份）→ 同一 Compose 项目更新唯一 Go 服务 → 健康检查；
# 健康失败自动回滚到旧镜像标签并留下失败报告。
#
# 与 prod 切换（cutover）的边界（dev_ops.md / README-go.md）：
#   - 普通版本发布走 docker compose 更新本栈 Compose 项目的唯一
#     art-ai-go 服务；**不重跑 ETL，不改写 migration-ready.txt**；
#   - 带迁移就绪证明的 cutover takeover 属于 prod 切换入口（由
#     scripts/finalize-go-production.sh 使用），普通发布不得调用；
#   - 默认待停机备份 production/data、production/storage-go、production/web-data；
#     新容器或健康失败时按备份范围恢复并以旧镜像标签重新拉起。仅 dev-test 可设
#     RELEASE_BACKUP_SCOPE=database（只备份/恢复 data，资产与 web-data 保留），
#     健康且成功清单写入后按 RELEASE_BACKUP_KEEP（1-2）回收更早的已结束发布备份。
#     full 范围也可设 RELEASE_BACKUP_KEEP（#66，prod 用），同样只在成功路径清理。
#
# 用法: bash release-server-steps.sh <tag> <sha> <remote_root>
#
# <remote_root> 与下列栈参数都由 scripts/release-env.py 按未纳入 Git 的
# deploy/local/environments.json 中该环境的设置传入，本脚本不写死任何主机路径：
#   RELEASE_COMPOSE_PROJECT  本栈 Compose 项目名（必填，来自环境文件 compose_project；
#                            仓库不写任何环境的项目名，#261）
#   RELEASE_SINGLE_STACK     =1 表示本机只有这一个 Plinth 项目（单栈主机）：镜像保留只看
#                            本项目，legacy 目录限在 <remote_root>/production/legacy-*
#   RELEASE_PROTECT_PROJECTS 共享主机上其他 Plinth Compose 项目（逗号分隔，环境文件
#                            protect_projects）；其容器引用的镜像不被清理
#   RELEASE_IMAGE_KEEP       镜像保留数（缺省 5）
#   RELEASE_BACKUP_SCOPE     full（缺省，全量备份；不设 KEEP 时不清理）或 database（仅 dev-test；
#                            只备份/恢复 production/data，发布成功后再清理旧备份）
#   RELEASE_BACKUP_KEEP      database 模式必填，full 模式可选（设置即在成功后清理），保留最新两个已结束发布备份，
#                            取值 1-2；进行中的快照可临时排除，诊断日志独立保留
#   同一发布根的发布备份/恢复、备份清理与手工恢复共用 <root>/.release.lock；
#   本脚本在构建或改动数据前获取，retention 继承该描述符，缺失或伪造即拒绝。
#   RELEASE_DATA_MODE        空（缺省，持久数据）或 ephemeral（仅 dev-test，#28）：叠加
#                            docker-compose.go-ephemeral.yml，数据/资产/缓存用匿名卷，每次发布
#                            --renew-anon-volumes 得到全新数据；不做发布备份（与 RELEASE_BACKUP_* 互斥），
#                            失败时旧镜像同样以全新数据拉起，成功后清理旧匿名卷
#   RELEASE_UPSTREAM_SHAPE   空（缺省，真实上游）、fake 或 mixed（后两者仅与 RELEASE_DATA_MODE=ephemeral 同用，
#                            #219/#416）：以 Dockerfile.fake-upstream 构建 art-ai-go-fake-upstream:<tag>，叠加
#                            对应的 fake 上游叠加文件，先启动并等待 fake-upstream 健康，再更新 art-ai-go。
#                            fake 把全部 Provider 与对话模型连接指向 fake 并换成 fake 密钥；mixed 只把生成
#                            Provider 指向 fake（叠加文件不动对话连接），对话连接沿用运行环境文件的真实网关。
#                            成功后只保留本次 fake 镜像。空值发布到 ephemeral 栈时，成功后移除本项目
#                            遗留的 fake-upstream 容器与镜像（非强制 docker rmi）
#   RELEASE_ALLOW_BOOTSTRAP  =1 时允许空栈首次启动（无旧容器、无数据库）
#   GO_PROD_*_DIR / GO_LEGACY_*_DIR / GO_WEB_BIND_IP / GO_WEB_HOST_PORT / MCP_PUBLIC_BIND_IP / MCP_PUBLIC_HOST_PORT
#                            Compose 主机路径与绑定地址，导出给每次 compose 与预检；
#                            数据目录必须就是 <remote_root>/production/<名称>（未传时按此导出）；
#                            legacy 目录没有缺省值，单栈主机上必须在 <remote_root>/production/
#                            下以 legacy 开头，共享主机上须为不含 .. 的绝对路径。
#                            设置后成功发布写出 production/compose.env 供手工 compose。
#   RELEASE_EXTRA_COMPOSE_FILE 追加在主 Compose 文件之后的服务器本地覆盖文件（例如固定
#                            项目网络与容器地址），必须是 <remote_root>/production/ 下的普通文件；
#                            只用于本栈服务，隔离预检不使用它
#   RELEASE_VERSION          版本串（#676，release-env.py 给出）：经 GO_RELEASE_VERSION 构建参数链接进二进制，
#                            顶栏与 /api/version 的 release 显示它；空值表示不显示
#   RELEASE_BUILD_NETWORK    docker build --network（例如构建容器需用宿主源地址访问内网 Go 代理或基础镜像源）
#   RELEASE_GOPROXY          docker build 的 GOPROXY 构建参数（缺省用 Dockerfile 默认值）
#   RELEASE_NPM_REGISTRY     docker build 的 NPM_REGISTRY 构建参数（缺省为公共 registry.npmjs.org）
#   RELEASE_BUILD_ADD_HOSTS  docker build --add-host，逗号分隔的 主机名:地址（解析内网 Go 代理等构建依赖主机）
#   ART_AI_PROTECTED_PATHS   本栈根与环境文件 protected_paths（冒号分隔）；发布本身不用，只记入
#                            production/compose.env，供在该主机手工运行的备份/ETL/finalize 读取（#334）
set -euo pipefail
# Release artifacts can contain private data. Do not inherit a permissive mask.
umask 077

TAG="$1"
SHA="$2"
ROOT="${3:?usage: release-server-steps.sh <tag> <sha> <remote_root>}"
case "$ROOT" in
  /*) ;;
  *) echo "[server] remote_root must be an absolute path; nothing was changed" >&2; exit 1 ;;
esac
APP="$ROOT/app"
# #733: the prod phases read the prepared source tree app.next; nothing else may be named.
case "${RELEASE_APP_DIR:-}" in
  "" | "$ROOT/app") ;;
  "$ROOT/app.next") APP="$ROOT/app.next" ;;
  *) echo "[server] RELEASE_APP_DIR may only be $ROOT/app or $ROOT/app.next; nothing was changed" >&2; exit 1 ;;
esac
RUNTIME_ENV="$ROOT/production/runtime.env"
# Compose always reads the running tree: a prepared app.next only becomes app/ when it is activated.
COMPOSE_FILE="$ROOT/app/docker-compose.go-production.yml"
COMPOSE_PROJECT=${RELEASE_COMPOSE_PROJECT:-}
SINGLE_STACK=${RELEASE_SINGLE_STACK:-0}
PROTECT_PROJECTS=${RELEASE_PROTECT_PROJECTS:-}
if ! [[ "$COMPOSE_PROJECT" =~ ^[a-z0-9][a-z0-9_-]{0,62}$ ]]; then
  echo "[server] RELEASE_COMPOSE_PROJECT is required (the environment's compose_project); nothing was changed" >&2
  exit 1
fi
if ! [[ "$SINGLE_STACK" =~ ^[01]$ ]] || ! [[ "$PROTECT_PROJECTS" =~ ^([a-z0-9][a-z0-9_-]{0,62}(,[a-z0-9][a-z0-9_-]{0,62})*)?$ ]] ||
  { [ "$SINGLE_STACK" = 1 ] && [ -n "$PROTECT_PROJECTS" ]; } || ! [[ "${RELEASE_IMAGE_KEEP:-5}" =~ ^[1-9]$ ]]; then
  echo "[server] RELEASE_SINGLE_STACK, RELEASE_PROTECT_PROJECTS or RELEASE_IMAGE_KEEP is invalid; nothing was changed" >&2
  exit 1
fi
# #364: only the disposable dev-test stack may opt into a database-only
# snapshot. The default stays the full data/storage-go/web-data backup and no
# backup retention; a full backup may set RELEASE_BACKUP_KEEP (#66).
BACKUP_SCOPE=${RELEASE_BACKUP_SCOPE:-full}
BACKUP_KEEP=${RELEASE_BACKUP_KEEP:-}
case "$BACKUP_SCOPE" in
  full)
    if [ -n "$BACKUP_KEEP" ] && ! [[ "$BACKUP_KEEP" =~ ^[12]$ ]]; then
      echo "[server] RELEASE_BACKUP_KEEP must be 1-2 when set; nothing was changed" >&2
      exit 1
    fi
    BACKUP_TARGETS=(data storage-go web-data)
    BACKUP_TARGETS_CSV=data,storage-go,web-data
    ;;
  database)
    if ! [[ "$BACKUP_KEEP" =~ ^[12]$ ]]; then
      echo "[server] RELEASE_BACKUP_SCOPE=database requires RELEASE_BACKUP_KEEP=1-2; nothing was changed" >&2
      exit 1
    fi
    BACKUP_TARGETS=(data)
    BACKUP_TARGETS_CSV=data
    ;;
  *)
    echo "[server] RELEASE_BACKUP_SCOPE must be full or database; nothing was changed" >&2
    exit 1
    ;;
esac
# #28: ephemeral data mode (dev-test). Default (empty) keeps every existing branch.
DATA_MODE=${RELEASE_DATA_MODE:-}
case "$DATA_MODE" in
  "") ;;
  ephemeral)
    if [ -n "${RELEASE_BACKUP_SCOPE:-}" ] || [ -n "${RELEASE_BACKUP_KEEP:-}" ]; then
      echo "[server] RELEASE_DATA_MODE=ephemeral cannot be combined with RELEASE_BACKUP_SCOPE/RELEASE_BACKUP_KEEP; nothing was changed" >&2
      exit 1
    fi
    ;;
  *)
    echo "[server] RELEASE_DATA_MODE must be empty or ephemeral; nothing was changed" >&2
    exit 1
    ;;
esac
# #219/#416: upstream shape. fake and mixed only ride on the disposable ephemeral stack.
UPSTREAM_SHAPE=${RELEASE_UPSTREAM_SHAPE:-}
case "$UPSTREAM_SHAPE" in
  "") ;;
  fake | mixed)
    if [ "$DATA_MODE" != ephemeral ]; then
      echo "[server] RELEASE_UPSTREAM_SHAPE=$UPSTREAM_SHAPE requires RELEASE_DATA_MODE=ephemeral; nothing was changed" >&2
      exit 1
    fi
    ;;
  *)
    echo "[server] RELEASE_UPSTREAM_SHAPE must be empty, fake or mixed; nothing was changed" >&2
    exit 1
    ;;
esac
# #676: release string shown next to the brand and in /api/version's release; linked in
# with the same build-argument channel as GO_SOURCE_COMMIT. Empty builds show none.
RELEASE_VERSION=${RELEASE_VERSION:-}
if [ -n "$RELEASE_VERSION" ] && ! [[ "$RELEASE_VERSION" =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$ ]]; then
  echo "[server] RELEASE_VERSION may only hold letters, digits, dot, underscore and hyphen; nothing was changed" >&2
  exit 1
fi
# #733: prod phases. prepare checks a loaded image and the unpacked app.next and writes the
# prepared-release record, without building, stopping or replacing anything; activate re-checks
# that record against the host under the lock, copies the configuration, moves app.next into app/
# and runs the ordinary stop / backup / up / health / manifest path without a build; finish (after
# acceptance) removes this release's full backup and the record; discard drops a prepared (or
# failed) release and keeps evidence. Empty keeps every existing branch.
PHASE=${RELEASE_PHASE:-}
IMAGE_ID=${RELEASE_IMAGE_ID:-}
IMAGE_LAYERS_SHA=${RELEASE_IMAGE_LAYERS_SHA:-}
PREPARE_NOTES=${RELEASE_PREPARE_NOTES:-}
PREPARED_SHA=${RELEASE_PREPARED_SHA:-}
DISCARD_RECOVERED=${RELEASE_DISCARD_RECOVERED:-}
PREPARE_PENDING=${RELEASE_PREPARE_PENDING:-}
case "$PHASE" in
  "")
    if [ -n "$IMAGE_ID$IMAGE_LAYERS_SHA$PREPARE_NOTES$PREPARED_SHA$DISCARD_RECOVERED$PREPARE_PENDING" ] || [ "$APP" != "$ROOT/app" ]; then
      echo "[server] RELEASE_IMAGE_*, RELEASE_PREPARE_NOTES, RELEASE_PREPARED_SHA, RELEASE_DISCARD_RECOVERED, RELEASE_PREPARE_PENDING and app.next only apply with RELEASE_PHASE; nothing was changed" >&2
      exit 1
    fi
    ;;
  prepare | activate | finish | discard)
    if [ "$DATA_MODE" = ephemeral ] || [ -n "$UPSTREAM_SHAPE" ]; then
      echo "[server] RELEASE_PHASE cannot be combined with ephemeral data or a fake upstream shape; nothing was changed" >&2
      exit 1
    fi
    if ! [[ "$TAG" =~ ^[0-9a-f]{7,40}-[0-9]{8}T[0-9]{6}Z$ ]] || ! [[ "$SHA" =~ ^[0-9a-f]{40}$ ]] || [ "${SHA#"${TAG%%-*}"}" = "$SHA" ]; then
      echo "[server] RELEASE_PHASE needs a test image tag and the full revision it names; nothing was changed" >&2
      exit 1
    fi
    if ! [[ "$PREPARE_NOTES" =~ ^([a-z0-9][a-z0-9_-]{0,63}(,[a-z0-9][a-z0-9_-]{0,63})*)?$ ]]; then
      echo "[server] RELEASE_PREPARE_NOTES must be comma-separated words; nothing was changed" >&2
      exit 1
    fi
    ;;
  *)
    echo "[server] RELEASE_PHASE must be empty, prepare, activate, finish or discard; nothing was changed" >&2
    exit 1
    ;;
esac
if [ "$PHASE" = prepare ] || [ "$PHASE" = activate ]; then
  if ! [[ "$IMAGE_ID" =~ ^sha256:[0-9a-f]{64}$ ]] || ! [[ "$IMAGE_LAYERS_SHA" =~ ^sha256:[0-9a-f]{64}$ ]] ||
    [ -z "$RELEASE_VERSION" ] || [ "$APP" != "$ROOT/app.next" ]; then
    echo "[server] RELEASE_PHASE=$PHASE needs RELEASE_IMAGE_ID, RELEASE_IMAGE_LAYERS_SHA, RELEASE_VERSION and RELEASE_APP_DIR=$ROOT/app.next; nothing was changed" >&2
    exit 1
  fi
elif [ -n "$PHASE" ] && [ "$APP" != "$ROOT/app" ]; then
  echo "[server] RELEASE_PHASE=$PHASE runs from $ROOT/app; nothing was changed" >&2
  exit 1
fi
# F1: activate names the digest of the whole record the user approved on the card.
if [ "$PHASE" = activate ]; then
  if ! [[ "$PREPARED_SHA" =~ ^sha256:[0-9a-f]{64}$ ]]; then
    echo "[server] RELEASE_PHASE=activate needs RELEASE_PREPARED_SHA, the digest of the record approved on the card; nothing was changed" >&2
    exit 1
  fi
elif [ -n "$PREPARED_SHA" ]; then
  echo "[server] RELEASE_PREPARED_SHA only applies to RELEASE_PHASE=activate; nothing was changed" >&2
  exit 1
fi
if [ -n "$DISCARD_RECOVERED" ] && { [ "$DISCARD_RECOVERED" != 1 ] || [ "$PHASE" != discard ]; }; then
  echo "[server] RELEASE_DISCARD_RECOVERED=1 only applies to RELEASE_PHASE=discard; nothing was changed" >&2
  exit 1
fi
# M3: prepare names the marker its own unpack left (the local process ID).
# #743: the local opt-in to align image keys to the chat key; only activate, only with the word.
ALIGN_PROVIDER_KEYS=${RELEASE_ALIGN_PROVIDER_KEYS:-}
if [ -n "$ALIGN_PROVIDER_KEYS" ] && { [ "$ALIGN_PROVIDER_KEYS" != 1 ] || [ "$PHASE" != activate ]; }; then
  echo "[server] RELEASE_ALIGN_PROVIDER_KEYS=1 only applies to RELEASE_PHASE=activate; nothing was changed" >&2
  exit 1
fi
if [ "$PHASE" = prepare ]; then
  if ! [[ "$PREPARE_PENDING" =~ ^[1-9][0-9]{0,9}$ ]]; then
    echo "[server] RELEASE_PHASE=prepare needs RELEASE_PREPARE_PENDING, the process ID its unpack wrote; nothing was changed" >&2
    exit 1
  fi
elif [ -n "$PREPARE_PENDING" ]; then
  echo "[server] RELEASE_PREPARE_PENDING only applies to RELEASE_PHASE=prepare; nothing was changed" >&2
  exit 1
fi
if [ -n "$PHASE" ]; then
  # M2: no phase leaves bytecode in app.next or app/ (the tree digest covers every file).
  export PYTHONDONTWRITEBYTECODE=1
fi
COMPOSE_SERVICE=art-ai-go
CONTAINER="${COMPOSE_PROJECT}-${COMPOSE_SERVICE}-1"
FAKE_SERVICE=fake-upstream
FAKE_CONTAINER="${COMPOSE_PROJECT}-${FAKE_SERVICE}-1"
FAKE_IMAGE_REPOSITORY=art-ai-go-fake-upstream
MANIFEST="$ROOT/releases/manifest.txt"
PREPARED="$ROOT/releases/prepared.env"
CONFIG_COPY="$ROOT/backups/config-previous"
REPORT_DIR="$ROOT/production/reports/release-failures"
# Round 4 (#733): discard evidence is archived outside the <tag>-*.txt failure reports that the retention
# helper reads with a 4096-byte limit, and keeps only the newest discards of each tag.
EVIDENCE_DIR="$REPORT_DIR/discarded"
DISCARD_EVIDENCE_KEEP=8
BACKUP_DIR="$ROOT/backups"

# One cooperative lock per release root: deployment backup/restore, release
# backup retention and the documented manual recovery share it. Acquire it
# before any build or data change; an inherited descriptor from
# release-lock.py run must validate, otherwise refuse. A missing helper fails
# closed instead of running without exclusion.
RELEASE_LOCK_HELPER="$APP/scripts/release-lock.py"
if [ "$PHASE" = activate ]; then
  # L1: activate runs nothing from app.next before its digest is checked; the running tree locks.
  RELEASE_LOCK_HELPER="$ROOT/app/scripts/release-lock.py"
fi
if [ ! -f "$RELEASE_LOCK_HELPER" ] || [ -L "$RELEASE_LOCK_HELPER" ]; then
  echo "[server] release lock helper is missing; nothing was changed" >&2
  exit 1
fi
if [ -n "${RELEASE_LOCK_FD:-}" ] || [ -n "${RELEASE_LOCK_ROOT:-}" ]; then
  if ! python3 "$RELEASE_LOCK_HELPER" validate --root "$ROOT"; then
    echo "[server] inherited release lock is invalid; nothing was changed" >&2
    exit 1
  fi
else
  SELF=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
  exec python3 "$RELEASE_LOCK_HELPER" run --root "$ROOT" -- bash "$SELF" "$@"
fi

# #733: the phases check content, not time, and only under the lock taken above. The identity of
# an image is its local ID, the digest of its RootFS.Layers lines (each ending in a newline) and its
# revision / version (tag) / release labels; release-promotion.py computes the same digest.
phase_refuse() {
  echo "[server] $PHASE refused: $1; nothing was changed" >&2
  exit 1
}
image_identity() { # $1=image; prints "<id> <layers digest> <revision> <version> <release>"
  local inspected
  inspected=$(docker image inspect "$1" 2>/dev/null) || return 1
  printf '%s' "$inspected" | python3 -c '
import hashlib, json, sys
row = json.load(sys.stdin)[0]
labels = (row.get("Config") or {}).get("Labels") or {}
layers = row["RootFS"]["Layers"]
print(row["Id"], "sha256:" + hashlib.sha256("".join(layer + "\n" for layer in layers).encode()).hexdigest(),
      *(labels.get(key) or "-" for key in ("org.opencontainers.image.revision", "org.opencontainers.image.version",
                                            "io.github.lexwdex.plinth.release")))'
}
running_tag() {
  docker inspect -f '{{.Config.Image}}' "$CONTAINER" 2>/dev/null | sed 's|^art-ai-go-production:||'
}
check_phase_image() {
  local identity id layers revision version release
  identity=$(image_identity "art-ai-go-production:$TAG") || phase_refuse "image art-ai-go-production:$TAG is not on this host"
  read -r id layers revision version release <<<"$identity"
  [ "$id" = "$IMAGE_ID" ] || phase_refuse "the image ID of $TAG is $id, not $IMAGE_ID"
  [ "$layers" = "$IMAGE_LAYERS_SHA" ] || phase_refuse "the layer list of $TAG differs from the tested image"
  [ "$revision" = "$SHA" ] && [ "$version" = "$TAG" ] && [ "$release" = "$RELEASE_VERSION" ] ||
    phase_refuse "the image labels (revision $revision, version $version, release $release) do not match"
}
prepared_value() { # $1=key of the prepared-release record
  sed -n "s/^$1=//p" "$PREPARED" | head -n 1
}
file_sha() { # $1=file; the sha256 of its bytes
  python3 -c 'import hashlib, sys; print("sha256:" + hashlib.sha256(open(sys.argv[1], "rb").read()).hexdigest())' "$1"
}
tree_sha() { # $1=directory; sha256 over its sorted "<path> TAB <sha256 of the bytes | link:<target> | dir>" lines
  python3 - "$1" <<'PY'
import hashlib, os, sys
root = sys.argv[1]
lines = []
for directory, names, files in os.walk(root):
    for name in names + files:
        path = os.path.join(directory, name)
        relative = os.path.relpath(path, root)
        if os.path.islink(path):
            value = "link:" + os.readlink(path)
        elif os.path.isdir(path):
            value = "dir"
        else:
            with open(path, "rb") as handle:
                value = hashlib.sha256(handle.read()).hexdigest()
        lines.append(f"{relative}\t{value}\n")
print("sha256:" + hashlib.sha256("".join(sorted(lines)).encode()).hexdigest())
PY
}
extra_compose_sha() { # the digest of RELEASE_EXTRA_COMPOSE_FILE, or "none"
  if [ -n "$EXTRA_COMPOSE_FILE" ]; then file_sha "$EXTRA_COMPOSE_FILE"; else echo none; fi
}
log_owner() { # "<uid>:<gid>" of the log directory, or "missing"
  python3 -c 'import os, sys
try:
    info = os.stat(sys.argv[1])
    print(f"{info.st_uid}:{info.st_gid}")
except OSError:
    print("missing")' "$LOG_DIR_HOST"
}
archive_evidence() { # $1=tag: appends stdin to its archive, then drops the oldest discards beyond the limit
  mkdir -p "$EVIDENCE_DIR"
  cat >>"$EVIDENCE_DIR/$1.txt"
  python3 -c 'import os, sys
path, tag, keep = sys.argv[1], sys.argv[2], int(sys.argv[3])
lines = open(path).read().splitlines(keepends=True)
starts = [i for i, line in enumerate(lines) if line.startswith("tag=%s sha=" % tag) and " stage=discarded" in line]
if len(starts) > keep:
    with open(path + ".rotate", "w") as rotated:
        rotated.writelines(lines[starts[-keep]:])
    os.replace(path + ".rotate", path)' "$EVIDENCE_DIR/$1.txt" "$1" "$DISCARD_EVIDENCE_KEEP"
}
PHASE_RUNNING=""
if [ -n "$PHASE" ]; then
  PHASE_RUNNING=$(running_tag || true)
  # Neither phase starts an empty stack: the bootstrap branch stays with the ordinary release.
  [ -n "$PHASE_RUNNING" ] || phase_refuse "no running $CONTAINER (the bootstrap branch is not available here)"
  # Round 4: <tag>-discarded.txt, the evidence name of unreleased #733 builds, is a <tag>-*.txt report to
  # the retention helper and may outgrow its limit: it moves into the archive before any helper runs.
  for legacy in "$REPORT_DIR"/*-discarded.txt; do
    [ -f "$legacy" ] && [ ! -L "$legacy" ] || continue
    legacy_tag=$(basename "$legacy" -discarded.txt)
    [[ "$legacy_tag" =~ ^[0-9a-f]{7,40}-[0-9]{8}T[0-9]{6}Z$ ]] &&
      head -n 1 "$legacy" | grep -q "^tag=$legacy_tag sha=[0-9a-f]* stage=discarded" || continue
    archive_evidence "$legacy_tag" <"$legacy"
    rm -f "$legacy"
  done
fi
if [ "$PHASE" = prepare ]; then
  # M3: the marker of this run's unpack; a later prepare (another terminal) replaces it and app.next.
  PENDING="$ROOT/releases/prepared.pending"
  [ -f "$PENDING" ] && [ ! -L "$PENDING" ] && head -n 1 "$PENDING" | grep -q "^tag=$TAG pid=$PREPARE_PENDING utc=" ||
    phase_refuse "$PENDING is not the marker of this prepare (a later prepare replaced app.next, or the unpack did not run); prepare again"
  [ "$PHASE_RUNNING" != "$TAG" ] || phase_refuse "$TAG already runs"
  [ -f "$MANIFEST" ] && [ ! -L "$MANIFEST" ] || phase_refuse "there is no success manifest"
  check_phase_image
fi
if [ "$PHASE" = activate ]; then
  # Drift: the record, the running release, the manifest and the image must be what prepare saw.
  [ -f "$PREPARED" ] && [ ! -L "$PREPARED" ] || phase_refuse "there is no prepared release (run prepare first)"
  [ "$(file_sha "$PREPARED")" = "$PREPARED_SHA" ] ||
    phase_refuse "the prepared record is not the record approved on the confirmation card (a later prepare replaced or dropped it); show the card again"
  for pair in "tag:$TAG" "revision:$SHA" "release:$RELEASE_VERSION" "image_id:$IMAGE_ID" "image_layers_sha:$IMAGE_LAYERS_SHA"; do
    [ "$(prepared_value "${pair%%:*}")" = "${pair#*:}" ] || phase_refuse "the prepared record names another ${pair%%:*}"
  done
  [ "$PHASE_RUNNING" = "$(prepared_value previous_tag)" ] ||
    phase_refuse "the running release changed since prepare ($PHASE_RUNNING, prepared over $(prepared_value previous_tag)); prepare again"
  [ -f "$MANIFEST" ] && [ "$(wc -l <"$MANIFEST" | tr -d ' ')" = "$(prepared_value manifest_lines)" ] &&
    [ "$(tail -n 1 "$MANIFEST")" = "$(prepared_value manifest_last)" ] || phase_refuse "the success manifest changed since prepare; prepare again"
  check_phase_image
  [ -d "$ROOT/app.next" ] && [ ! -L "$ROOT/app.next" ] && [ -f "$ROOT/app.next/docker-compose.go-production.yml" ] ||
    phase_refuse "$ROOT/app.next is missing or incomplete; prepare again"
  # F1/L1: before any script in app.next runs (capacity, preflight helpers).
  [ "$(tree_sha "$ROOT/app.next")" = "$(prepared_value app_tree_sha)" ] || phase_refuse "app.next changed since prepare; prepare again"
  [ "$(file_sha "$RUNTIME_ENV")" = "$(prepared_value runtime_env_sha)" ] || phase_refuse "runtime.env changed since prepare; prepare again"
  # A fixed tag cannot take a second snapshot: an earlier activation of it left this one.
  if [ -e "$BACKUP_DIR/release-$TAG" ] || [ -L "$BACKUP_DIR/release-$TAG" ]; then
    phase_refuse "$BACKUP_DIR/release-$TAG exists from an earlier activation of $TAG: run release-env.py discard (it keeps evidence and removes that snapshot), prepare again, then activate"
  fi
fi
if [ "$PHASE" = discard ]; then
  [ "$PHASE_RUNNING" != "$TAG" ] || phase_refuse "$TAG is the running release; roll forward instead of discarding it"
  if [ -f "$MANIFEST" ] && grep -q "^$TAG " "$MANIFEST"; then
    phase_refuse "$TAG is a successful release in the manifest (after a manual rollback it can neither be discarded nor activated again): release a new tag on dev-test and prepare that"
  fi
  # F3: the record (and app.next) of another release stay.
  RECORD_OURS=0
  if [ -e "$PREPARED" ] || [ -L "$PREPARED" ]; then
    [ -f "$PREPARED" ] && [ ! -L "$PREPARED" ] || phase_refuse "the prepared-release record is not a regular file"
    if [ "$(prepared_value tag)" = "$TAG" ] && [ "$(prepared_value revision)" = "$SHA" ]; then
      RECORD_OURS=1
    else
      echo "[server] the prepared record names $(prepared_value tag); it and app.next are kept"
    fi
  fi
  SNAPSHOT="$BACKUP_DIR/release-$TAG"
  # M1: only reports of this preparation count: utc not before its prepared_at, or, once its record is gone
  # (a later prepare dropped it), not before the snapshot's scope file, written when this activation began.
  REPORTS_SINCE=""
  if [ "$RECORD_OURS" = 1 ]; then
    REPORTS_SINCE=$(prepared_value prepared_at)
  elif [ -f "$SNAPSHOT/scope" ]; then
    REPORTS_SINCE=$(python3 -c 'import os, sys, time
print(time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(int(os.stat(sys.argv[1]).st_mtime))))' "$SNAPSHOT/scope")
  fi
  if [ -d "$SNAPSHOT" ] && [ "$DISCARD_RECOVERED" != 1 ]; then
    [ "$(docker inspect -f '{{.State.Running}}' "$CONTAINER" 2>/dev/null || true)" = true ] ||
      phase_refuse "$CONTAINER is not running: the previous release was not brought back, so $SNAPSHOT may be the only copy of its data; recover by hand (docs/deployment.md §7), then discard with --i-have-recovered"
    # F2: the snapshot of an activation goes only after its rollback ended healthy; otherwise it may be
    # the only copy of the data. --i-have-recovered (RELEASE_DISCARD_RECOVERED=1) follows a manual recovery.
    DISCARD_STAGES=""
    for report in "$REPORT_DIR/$TAG"-*.txt; do
      [ -f "$report" ] && [ ! -L "$report" ] || continue
      report_utc=$(sed -n 's/^utc=//p' "$report" | head -n 1)
      [ -n "$REPORTS_SINCE" ] && [ -n "$report_utc" ] && [[ ! "$report_utc" < "$REPORTS_SINCE" ]] || continue
      stage=$(head -n 1 "$report" | sed -n "s/^tag=$TAG sha=[0-9a-f]* stage=\([a-z0-9-]*\).*/\1/p")
      [ -z "$stage" ] || [ "$stage" = discarded ] || DISCARD_STAGES="$DISCARD_STAGES $stage"
    done
    [ -n "$DISCARD_STAGES" ] || phase_refuse "no failure report of this preparation names $TAG: the activation may have been interrupted (a broken ssh session, a killed process); check which release runs and whether it is healthy, recover by hand (docs/deployment.md §7), then discard with --i-have-recovered"
    for stage in $DISCARD_STAGES; do
      case "$stage" in
        backup-restore-failed | rollback-start-failed | rollback-also-unhealthy | candidate-stop-failed)
          phase_refuse "the activation of $TAG ended in $stage: the previous release was not restored healthy and $SNAPSHOT may be the only copy of its data; recover by hand (docs/deployment.md §7), then discard with --i-have-recovered" ;;
      esac
    done
    if [ -d "$SNAPSHOT/restore" ] && [ -n "$(ls -A "$SNAPSHOT/restore")" ]; then
      phase_refuse "the restore staging $SNAPSHOT/restore is not empty: a restore did not finish; recover by hand, then discard with --i-have-recovered"
    fi
  fi
  # The evidence is collected now and written only after the snapshot helper agreed and removed the
  # snapshot, so a refused discard never leaves a report that later counts as the end of this release.
  EVIDENCE="$(
    echo "tag=$TAG sha=$SHA stage=discarded previous_image_tag=$PHASE_RUNNING"
    echo "utc=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    [ "$DISCARD_RECOVERED" != 1 ] || echo "recovered_by_hand=1"
    [ "$RECORD_OURS" != 1 ] || sed 's/^/prepared./' "$PREPARED"
    if [ -d "$SNAPSHOT" ]; then
      echo "backup=$SNAPSHOT entries=$(ls -1 "$SNAPSHOT" | tr '\n' ',')"
    fi
  )"
  if [ -d "$SNAPSHOT" ]; then
    # The snapshot of a failed activation; the helper of the newer tree knows --discard-tag.
    BACKUP_HELPER="$ROOT/app/scripts/retain-release-backups.py"
    [ ! -f "$ROOT/app.next/scripts/retain-release-backups.py" ] || BACKUP_HELPER="$ROOT/app.next/scripts/retain-release-backups.py"
    RECOVERED_FLAG=()
    [ "$DISCARD_RECOVERED" != 1 ] || RECOVERED_FLAG=(--i-have-recovered)
    if ! python3 "$BACKUP_HELPER" --root "$ROOT" --project "$COMPOSE_PROJECT" --discard-tag "$TAG" \
      ${RECOVERED_FLAG[@]+"${RECOVERED_FLAG[@]}"} --apply; then
      echo "[server] discard refused: the snapshot $SNAPSHOT was not removed (see the helper output above); no discard evidence was written" >&2
      exit 1
    fi
  fi
  # M1: appended, never overwritten; the failure reports of the tag move into the archive.
  {
    printf '%s\n' "$EVIDENCE"
    for report in "$REPORT_DIR/$TAG"-*.txt; do
      [ -f "$report" ] && [ ! -L "$report" ] || continue
      echo "merged_report=$(basename "$report")"
      sed 's/^/  /' "$report"
    done
  } | archive_evidence "$TAG"
  for report in "$REPORT_DIR/$TAG"-*.txt; do
    [ -f "$report" ] && [ ! -L "$report" ] || continue
    rm -f "$report"
  done
  if [ "$RECORD_OURS" = 1 ] || [ ! -e "$PREPARED" ]; then
    if [ -L "$ROOT/app.next" ]; then
      phase_refuse "$ROOT/app.next is a symlink"
    fi
    rm -rf "$ROOT/app.next"
  fi
  if docker image inspect "art-ai-go-production:$TAG" >/dev/null 2>&1 &&
    ! docker rmi "art-ai-go-production:$TAG" >/dev/null; then
    echo "[server] WARNING: image art-ai-go-production:$TAG was not removed" >&2
  fi
  [ "$RECORD_OURS" != 1 ] || rm -f "$PREPARED"
  # #743: the key-alignment copies of runtime.env (config-previous keeps the file from before the activation).
  rm -f "$ROOT"/production/runtime.env.bak-keys-* "$ROOT"/production/.runtime.env.align-*
  echo "[server] discarded $TAG; evidence $EVIDENCE_DIR/$TAG.txt"
  exit 0
fi

# 栈布局：调用方传入的 Compose 主机路径和绑定地址；所有 compose 调用与预检
# 一致，备份、恢复与容量检查的路径仍固定在 $ROOT/production 下。
# 每个键都是可选的：未传（或为空）的键直接跳过，Compose 用自己的缺省值；对外 MCP 监听（#332）
# 的主机侧 MCP_PUBLIC_BIND_IP / MCP_PUBLIC_HOST_PORT 同样，两个都不传时发布行为与此前一致。
LAYOUT_KEYS="GO_WEB_BIND_IP GO_WEB_HOST_PORT GO_PROD_DB_DIR GO_PROD_STORAGE_DIR GO_PROD_WEB_DATA_DIR
GO_PROD_LOG_DIR GO_LEGACY_GENERATED_IMAGES_DIR GO_LEGACY_ASSET_CACHE_DIR GO_LEGACY_THUMBNAIL_CACHE_DIR
GO_LEGACY_INPUT_ASSETS_DIR MCP_PUBLIC_BIND_IP MCP_PUBLIC_HOST_PORT"
STACK_LAYOUT=0
valid_ipv4() {
  local octet
  local -a parts
  IFS=. read -r -a parts <<<"$1"
  [ "${#parts[@]}" = 4 ] || return 1
  for octet in "${parts[@]}"; do
    [[ "$octet" =~ ^(0|[1-9][0-9]{0,2})$ ]] && [ "$octet" -le 255 ] || return 1
  done
}
validate_stack_layout() {
  local key value expected
  for key in $LAYOUT_KEYS; do
    value=$(printenv "$key" || true)
    [ -n "$value" ] || continue
    STACK_LAYOUT=1
    case "$key" in
      MCP_PUBLIC_BIND_IP)
        if valid_ipv4 "$value"; then expected="$value"; else expected=""; fi
        ;;
      MCP_PUBLIC_HOST_PORT)
        if [[ "$value" =~ ^[1-9][0-9]{0,4}$ ]] && [ "$value" -le 65535 ]; then expected="$value"; else expected=""; fi
        ;;
      GO_PROD_DB_DIR) expected="$ROOT/production/data" ;;
      GO_PROD_STORAGE_DIR) expected="$ROOT/production/storage-go" ;;
      GO_PROD_WEB_DATA_DIR) expected="$ROOT/production/web-data" ;;
      GO_PROD_LOG_DIR) expected="$ROOT/production/logs" ;;
      GO_LEGACY_*)
        case "$value" in
          "$ROOT"/production/legacy[-/][a-z]*) expected="$value" ;;
          /*) [ "$SINGLE_STACK" = 1 ] && expected="" || expected="$value" ;;
          *) expected="" ;;
        esac
        ;;
      *) expected="$value" ;;
    esac
    case "$value" in *..*) expected="" ;; esac
    if [ "$value" != "$expected" ]; then
      case "$key" in
        MCP_PUBLIC_*) echo "[server] $key is not valid (an IPv4 address or a port number); nothing was changed" >&2 ;;
        *) echo "[server] $key does not match the release root layout; nothing was changed" >&2 ;;
      esac
      exit 1
    fi
    export "$key"
  done
}
validate_stack_layout
# 数据目录固定在发布根之下；未传时按发布根导出（Compose 文件不带主机路径缺省值）。
export GO_PROD_DB_DIR="${GO_PROD_DB_DIR:-$ROOT/production/data}"
export GO_PROD_STORAGE_DIR="${GO_PROD_STORAGE_DIR:-$ROOT/production/storage-go}"
export GO_PROD_WEB_DATA_DIR="${GO_PROD_WEB_DATA_DIR:-$ROOT/production/web-data}"
export GO_PROD_LOG_DIR="${GO_PROD_LOG_DIR:-$ROOT/production/logs}"
export GO_PROD_ROOT="$ROOT/production"
# #206：测试与生产都必须以 DEBUG 级别把日志写到 production/logs。级别由部署
# 脚本固定，不提供关闭入口；write_compose_env 把它记入手工 compose 的插值文件，
# 候选健康后 verify_debug_log 校验本次启动的 DEBUG 标记确实落盘。
export GO_LOG_LEVEL=debug

# 手工 compose 用的插值文件（不含密钥）：docker compose --env-file production/runtime.env
#   --env-file production/compose.env -p <项目> -f app/docker-compose.go-production.yml
#   [-f <RELEASE_EXTRA_COMPOSE_FILE>] …（后给的 --env-file 覆盖先给的）
write_compose_env() {
  local key value staged target="$ROOT/production/compose.env"
  [ "$STACK_LAYOUT" = 1 ] || return 0
  staged=$(mktemp "$target.XXXXXX") || return 1
  {
    echo "# Written by release-server-steps.sh after the last successful release; no secrets."
    echo "GO_IMAGE_TAG=$TAG"
    echo "GO_SOURCE_COMMIT=$SHA"
    echo "GO_LOG_LEVEL=$GO_LOG_LEVEL"
    echo "GO_RUNTIME_ENV_FILE=$RUNTIME_ENV"
    if [ "$DATA_MODE" = ephemeral ]; then
      echo "RELEASE_DATA_MODE=ephemeral"
      echo "RELEASE_UPSTREAM_SHAPE=${UPSTREAM_SHAPE:-live}"
    else
      echo "RELEASE_BACKUP_SCOPE=$BACKUP_SCOPE"
      echo "RELEASE_BACKUP_TARGETS=$BACKUP_TARGETS_CSV"
    fi
    for key in $LAYOUT_KEYS ART_AI_PROTECTED_PATHS; do
      value=$(printenv "$key" || true)
      [ -z "$value" ] || echo "$key=$value"
    done
  } >"$staged" && mv "$staged" "$target" && return 0
  rm -f "$staged" || true
  return 1
}
HEALTH_HOST=${GO_WEB_BIND_IP:-127.0.0.1}
if [ "$HEALTH_HOST" = 0.0.0.0 ]; then
  HEALTH_HOST=127.0.0.1
fi
BASE="http://$HEALTH_HOST:${GO_WEB_HOST_PORT:-13333}"

# 空栈首次启动只在显式允许、本项目没有任何容器且没有数据库时进行。
BOOTSTRAP=0
if [ "${RELEASE_ALLOW_BOOTSTRAP:-0}" = 1 ]; then
  EXISTING_CONTAINERS=$(docker ps -aq --filter "label=com.docker.compose.project=$COMPOSE_PROJECT")
  if [ -z "$EXISTING_CONTAINERS" ]; then
    if [ "$DATA_MODE" != ephemeral ] && [ -e "$ROOT/production/data/art-ai.db" ]; then
      echo "[server] database exists without a $COMPOSE_PROJECT container; inspect before releasing" >&2
      exit 1
    fi
    BOOTSTRAP=1
  fi
fi
COMPOSE_FILES=(-f "$COMPOSE_FILE")
EXTRA_COMPOSE_FILE=${RELEASE_EXTRA_COMPOSE_FILE:-}
if [ -n "$EXTRA_COMPOSE_FILE" ]; then
  case "$EXTRA_COMPOSE_FILE" in
    "$ROOT"/production/*.yml | "$ROOT"/production/*.yaml) ;;
    *) EXTRA_COMPOSE_FILE="" ;;
  esac
  case "${RELEASE_EXTRA_COMPOSE_FILE}" in *..*) EXTRA_COMPOSE_FILE="" ;; esac
  if [ -z "$EXTRA_COMPOSE_FILE" ] || [ -L "$EXTRA_COMPOSE_FILE" ] || [ ! -f "$EXTRA_COMPOSE_FILE" ]; then
    echo "[server] RELEASE_EXTRA_COMPOSE_FILE must be a regular file under $ROOT/production; nothing was changed" >&2
    exit 1
  fi
  COMPOSE_FILES+=(-f "$EXTRA_COMPOSE_FILE")
fi
if [ "$DATA_MODE" = ephemeral ]; then
  EPHEMERAL_COMPOSE_FILE="$APP/docker-compose.go-ephemeral.yml"
  if [ -L "$EPHEMERAL_COMPOSE_FILE" ] || [ ! -f "$EPHEMERAL_COMPOSE_FILE" ]; then
    echo "[server] $EPHEMERAL_COMPOSE_FILE must be a regular file; nothing was changed" >&2
    exit 1
  fi
  # After the main file, before the host-local override.
  COMPOSE_FILES=(-f "$COMPOSE_FILE" -f "$EPHEMERAL_COMPOSE_FILE")
  if [ -n "$UPSTREAM_SHAPE" ]; then
    # #416: the mixed shape overlays only the generation Providers, so the chat
    # connections keep the runtime environment's real gateway.
    if [ "$UPSTREAM_SHAPE" = mixed ]; then
      FAKE_COMPOSE_FILE="$APP/docker-compose.go-mixed-upstream.yml"
    else
      FAKE_COMPOSE_FILE="$APP/docker-compose.go-fake-upstream.yml"
    fi
    if [ -L "$FAKE_COMPOSE_FILE" ] || [ ! -f "$FAKE_COMPOSE_FILE" ] ||
      [ -L "$APP/Dockerfile.fake-upstream" ] || [ ! -f "$APP/Dockerfile.fake-upstream" ]; then
      echo "[server] the fake upstream overlay or Dockerfile.fake-upstream is missing; nothing was changed" >&2
      exit 1
    fi
    COMPOSE_FILES+=(-f "$FAKE_COMPOSE_FILE")
  fi
  if [ -n "$EXTRA_COMPOSE_FILE" ]; then
    COMPOSE_FILES+=(-f "$EXTRA_COMPOSE_FILE")
  fi
fi
BUILD_OPTIONS=()
if [ -n "${RELEASE_BUILD_NETWORK:-}" ]; then
  BUILD_OPTIONS+=(--network "$RELEASE_BUILD_NETWORK")
fi
if [ -n "${RELEASE_GOPROXY:-}" ]; then
  BUILD_OPTIONS+=(--build-arg GOPROXY="$RELEASE_GOPROXY")
fi
if [ -n "${RELEASE_NPM_REGISTRY:-}" ]; then
  BUILD_OPTIONS+=(--build-arg NPM_REGISTRY="$RELEASE_NPM_REGISTRY")
fi
if [ -n "${RELEASE_BUILD_ADD_HOSTS:-}" ]; then
  IFS=, read -r -a BUILD_ADD_HOSTS <<<"$RELEASE_BUILD_ADD_HOSTS"
  for entry in "${BUILD_ADD_HOSTS[@]}"; do
    case "$entry" in
      [A-Za-z0-9]*:[0-9A-Fa-f.:]*) BUILD_OPTIONS+=(--add-host "$entry") ;;
      *) echo "[server] RELEASE_BUILD_ADD_HOSTS entries must be host:address; nothing was changed" >&2; exit 1 ;;
    esac
  done
fi

# 本脚本由 ssh 直接执行（CWD 落在远端 home），所有路径一律绝对化。
compose() { # $1=image tag，其余为 compose 子命令
  local image_tag="$1"
  shift
  GO_IMAGE_TAG="$image_tag" \
    GO_SOURCE_COMMIT="$SHA" \
    GO_RUNTIME_ENV_FILE="$RUNTIME_ENV" \
    docker compose --env-file "$RUNTIME_ENV" \
      -p "$COMPOSE_PROJECT" "${COMPOSE_FILES[@]}" "$@"
}

health_ok() {
  [ "$(curl --connect-timeout 3 --max-time 5 -s -o /dev/null -w '%{http_code}' "$BASE/healthz")" = 200 ] &&
    [ "$(curl --connect-timeout 3 --max-time 5 -s -o /dev/null -w '%{http_code}' "$BASE/readyz")" = 200 ]
}

wait_healthy() { # $1=尝试次数
  local attempt
  for ((attempt = 0; attempt < "$1"; attempt++)); do
    if health_ok; then
      return 0
    fi
    sleep 3
  done
  return 1
}

# #733: finish runs here, after the stack layout and the health probe are known.
if [ "$PHASE" = finish ]; then
  [ -f "$PREPARED" ] && [ ! -L "$PREPARED" ] || phase_refuse "there is no prepared-release record"
  [ "$(prepared_value tag)" = "$TAG" ] && [ "$(prepared_value revision)" = "$SHA" ] ||
    phase_refuse "the prepared record names another release"
  read -r FINISH_IMAGE FINISH_REVISION < <(docker inspect -f '{{.Config.Image}} {{index .Config.Labels "org.opencontainers.image.revision"}}' \
    "$CONTAINER" 2>/dev/null || true)
  [ "${FINISH_IMAGE:-}" = "art-ai-go-production:$TAG" ] && [ "${FINISH_REVISION:-}" = "$SHA" ] ||
    phase_refuse "$TAG does not run here (finish follows a successful activation)"
  [ "$(tail -n 1 "$MANIFEST" 2>/dev/null | cut -d' ' -f1-2)" = "$TAG $SHA" ] ||
    phase_refuse "the last success manifest line is not $TAG $SHA"
  # F3: the full backup goes only while the accepted image runs and answers healthy.
  [ "$(docker inspect -f '{{.Image}}' "$CONTAINER" 2>/dev/null || true)" = "$(prepared_value image_id)" ] ||
    phase_refuse "$CONTAINER does not run the prepared image $(prepared_value image_id)"
  health_ok || phase_refuse "$TAG does not answer healthy (healthz/readyz); finish keeps the full backup until it does"
  if [ -d "$BACKUP_DIR/release-$TAG" ]; then
    python3 "$APP/scripts/retain-release-backups.py" --root "$ROOT" --project "$COMPOSE_PROJECT" --finish-tag "$TAG" --apply ||
      phase_refuse "the release backup $BACKUP_DIR/release-$TAG was not removed"
  fi
  if [ -L "$CONFIG_COPY" ]; then
    phase_refuse "$CONFIG_COPY is a symlink"
  fi
  rm -rf "$CONFIG_COPY"
  # #743: the key-alignment copies of runtime.env go with the other temporary copies.
  rm -f "$ROOT"/production/runtime.env.bak-keys-* "$ROOT"/production/.runtime.env.align-*
  rm -f "$PREPARED"
  echo "[server] finished $TAG: its full pre-release backup and configuration copy are removed; from now on roll forward"
  exit 0
fi

record_manifest() {
  local staged
  mkdir -p "$(dirname "$MANIFEST")" || return 1
  staged=$(mktemp "${MANIFEST}.XXXXXX") || return 1
  if [ -e "$MANIFEST" ] && ! cat "$MANIFEST" >"$staged"; then
    rm -f "$staged" || true
    return 1
  fi
  if echo "$TAG $SHA $(date -u +%Y-%m-%dT%H:%M:%SZ)" >>"$staged" && mv "$staged" "$MANIFEST"; then
    return 0
  fi
  rm -f "$staged" || true
  return 1
}

fail_report() { # $1=阶段 $2=旧镜像标签
  mkdir -p "$REPORT_DIR" || return 1
  {
    echo "tag=$TAG sha=$SHA stage=$1 previous_image_tag=${2:-none}"
    if [ "$DATA_MODE" = ephemeral ]; then
      echo "data_mode=ephemeral"
      echo "upstream_shape=${UPSTREAM_SHAPE:-live}"
    else
      echo "backup_scope=$BACKUP_SCOPE"
      echo "backup_targets=$BACKUP_TARGETS_CSV"
    fi
    echo "utc=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    echo "healthz=$(curl --connect-timeout 3 --max-time 5 -s -o /dev/null -w '%{http_code}' "$BASE/healthz" || true)"
    echo "readyz=$(curl --connect-timeout 3 --max-time 5 -s -o /dev/null -w '%{http_code}' "$BASE/readyz" || true)"
    [ "$DATA_MODE" = ephemeral ] || echo "backup=${BACKUP_DIR}/release-$TAG"
    if [ "$PHASE" = activate ]; then
      # L2: whether the log directory is back with its previous owner (activate chowns it after the stop).
      echo "log_owner_before=${LOG_OWNER_BEFORE:-unknown}"
      if [ "${LOG_OWNER_BEFORE:-}" = missing ] || [ "$(log_owner)" = "${LOG_OWNER_BEFORE:-}" ]; then
        echo "log_owner_restored=1"
      else
        echo "log_owner_restored=0"
        echo "log_owner_manual=as root, before the previous release starts: chown -R ${LOG_OWNER_BEFORE:-<previous uid:gid>} $LOG_DIR_HOST"
      fi
    fi
  } >"$REPORT_DIR/$TAG-$1.txt"
}

release_capacity_check() {
  echo "[server] capacity $1"
  if [ "$DATA_MODE" = ephemeral ]; then
    # Only the build headroom and the Docker root are measured; no backup, no
    # host data mounts are used in this mode.
    python3 "$APP/scripts/release-capacity.py" "$ROOT" - bootstrap "$BACKUP_DIR/release-$TAG"
    return
  fi
  if [ "$1" = bootstrap ]; then
    if [ "$BACKUP_SCOPE" = full ]; then
      python3 "$APP/scripts/release-capacity.py" "$ROOT" - bootstrap "$BACKUP_DIR/release-$TAG"
    else
      python3 "$APP/scripts/release-capacity.py" "$ROOT" - bootstrap "$BACKUP_DIR/release-$TAG" "$BACKUP_SCOPE"
    fi
    return
  fi
  if [ "$BACKUP_SCOPE" = full ]; then
    python3 "$APP/scripts/release-capacity.py" "$ROOT" "$CONTAINER" "$1" "$BACKUP_DIR/release-$TAG"
  else
    python3 "$APP/scripts/release-capacity.py" "$ROOT" "$CONTAINER" "$1" "$BACKUP_DIR/release-$TAG" "$BACKUP_SCOPE"
  fi
}

retain_test_images() {
  # Never run before candidate health and manifest success. No backup cleanup.
  local helper="${RETENTION_SCRIPT:-$APP/scripts/retain-art-ai-images.py}"
  local arguments=(--apply --rollback-image "art-ai-go-production:$OLD_TAG" --root "$ROOT" --project "$COMPOSE_PROJECT")
  local other
  if [ "$SINGLE_STACK" = 1 ]; then
    # Single-stack host: running image + this release's rollback image.
    arguments+=(--keep "${RELEASE_IMAGE_KEEP:-5}")
  else
    # Shared host: every other Plinth project keeps the images its containers use.
    for other in ${PROTECT_PROJECTS//,/ }; do
      arguments+=(--protect-project "$other")
    done
    if [ -n "${RELEASE_IMAGE_KEEP:-}" ]; then
      arguments+=(--keep "$RELEASE_IMAGE_KEEP")
    fi
  fi
  if ! python3 "$helper" "${arguments[@]}"; then
    echo "[server] WARNING: Plinth image retention incomplete; release remains successful" >&2
  fi
}

retain_release_backups() {
  # Old snapshots are pruned only when RELEASE_BACKUP_KEEP is set, and only
  # after the candidate is healthy and the success manifest is written.
  [ -n "$BACKUP_KEEP" ] || return 0
  local helper="$APP/scripts/retain-release-backups.py"
  if [ ! -f "$helper" ]; then
    echo "[server] WARNING: release backup retention helper is missing; release remains successful" >&2
    return 0
  fi
  if ! python3 "$helper" --root "$ROOT" --project "$COMPOSE_PROJECT" \
    --rollback-image "art-ai-go-production:$OLD_TAG" --keep "$BACKUP_KEEP" --apply; then
    echo "[server] WARNING: release backup retention incomplete; release remains successful" >&2
  fi
}

# #219/#416: the fake upstream service of the fake and mixed shapes. It starts
# before the application, so a refused or unhealthy fake stops the release before
# the running instance is replaced.
start_fake_upstream() {
  local attempt status
  [ -n "$UPSTREAM_SHAPE" ] || return 0
  echo "[server] fake upstream $TAG"
  if ! compose "$TAG" up -d --no-deps "$FAKE_SERVICE" 2>&1 | tail -1; then
    echo "[server] fake upstream did not start; the application was not replaced" >&2
    return 1
  fi
  for ((attempt = 0; attempt < 30; attempt++)); do
    status=$(docker inspect -f '{{.State.Health.Status}}' "$FAKE_CONTAINER" 2>/dev/null || true)
    [ "$status" = healthy ] && return 0
    sleep 2
  done
  echo "[server] fake upstream is not healthy; the application was not replaced" >&2
  return 1
}

# After success only: the fake and mixed shapes keep this release's fake image; a
# live release of the ephemeral stack removes this project's leftover fake
# service. Non-forced docker rmi only; failures warn and the release stays successful.
retain_fake_upstream() {
  local image
  [ "$DATA_MODE" = ephemeral ] || return 0
  if [ -z "$UPSTREAM_SHAPE" ]; then
    for image in $(docker ps -aq --filter "label=com.docker.compose.project=$COMPOSE_PROJECT" \
      --filter "label=com.docker.compose.service=$FAKE_SERVICE" 2>/dev/null || true); do
      docker rm -f "$image" >/dev/null 2>&1 ||
        echo "[server] WARNING: leftover fake upstream container $image was not removed" >&2
    done
  fi
  for image in $(docker images --format '{{.Repository}}:{{.Tag}}' "$FAKE_IMAGE_REPOSITORY" 2>/dev/null || true); do
    [ -n "$UPSTREAM_SHAPE" ] && [ "$image" = "$FAKE_IMAGE_REPOSITORY:$TAG" ] && continue
    docker rmi "$image" >/dev/null 2>&1 || echo "[server] WARNING: fake upstream image $image was not removed" >&2
  done
}

# Measurements fail closed. They are not a reservation against other services.
# Round 4 (#733): the phases build nothing (the image is loaded). prepare measures its preflight sample
# and the full backup, activate what its stop and full backup need; only a build needs the build headroom.
CAPACITY_FIRST="before-build"
[ "$PHASE" != prepare ] || CAPACITY_FIRST="before-prepare"
[ "$PHASE" != activate ] || CAPACITY_FIRST="before-stop"
if [ "$DATA_MODE" = ephemeral ]; then
  # The capacity helper expects the (empty) backups directory to exist.
  mkdir -p "$ROOT/production" "$BACKUP_DIR"
  if ! release_capacity_check bootstrap; then
    echo "[server] capacity check failed; previous service was not stopped" >&2
    exit 1
  fi
elif [ "$BOOTSTRAP" = 1 ]; then
  mkdir -p "$ROOT/production" "$BACKUP_DIR"
  if ! release_capacity_check bootstrap; then
    echo "[server] capacity check failed; nothing was started" >&2
    exit 1
  fi
elif ! release_capacity_check "$CAPACITY_FIRST"; then
  echo "[server] capacity check failed; previous service was not stopped" >&2
  exit 1
fi

if [ -n "$PHASE" ]; then
  # #733: prod never builds; the phases use the image tested on dev-test, checked above.
  echo "[server] no build: $PHASE uses the loaded image $TAG ($IMAGE_ID)"
else
echo "[server] build $TAG${RELEASE_VERSION:+ release=$RELEASE_VERSION}"
# 构建的 --add-host、GOPROXY 与 NPM_REGISTRY 来自环境文件的 build 设置（#248、#249）；
# 未设置时 npm 走公共 registry（#257）。
# dev-test 与 prod 栈运行含历史迁移工具的内部镜像目标（#259）；Dockerfile 默认目标是自部署镜像。
docker build ${BUILD_OPTIONS[@]+"${BUILD_OPTIONS[@]}"} \
  --target runtime-with-migration-tools \
  --build-arg GO_IMAGE_TAG="$TAG" --build-arg GO_SOURCE_COMMIT="$SHA" \
  --build-arg GO_RELEASE_VERSION="$RELEASE_VERSION" \
  -f "$APP/Dockerfile.go-runtime" -t "art-ai-go-production:$TAG" \
  "$APP" 2>&1 | tail -1
fi
if [ -n "$UPSTREAM_SHAPE" ]; then
  echo "[server] build fake upstream $TAG"
  docker build ${BUILD_OPTIONS[@]+"${BUILD_OPTIONS[@]}"} \
    --build-arg GO_IMAGE_TAG="$TAG" --build-arg GO_SOURCE_COMMIT="$SHA" \
    -f "$APP/Dockerfile.fake-upstream" -t "$FAKE_IMAGE_REPOSITORY:$TAG" \
    "$APP" 2>&1 | tail -1
fi

# #233：应用日志写入 production/logs。目录归镜像运行用户所有；在预检和停旧实例之前
# 用候选镜像以运行身份实际写删一次，不可写就中止，旧实例不动。
LOG_DIR_HOST="$ROOT/production/logs"
echo "[server] log directory $LOG_DIR_HOST"
read -r RUN_UID RUN_GID < <(docker run --rm --network none --entrypoint /bin/sh \
  "art-ai-go-production:$TAG" -c 'printf "%s %s\n" "$(id -u artai)" "$(id -g artai)"')
case "$RUN_UID:$RUN_GID" in
  0:*|*[!0-9:]*|:*|*:) echo "[server] runtime user identity is unavailable; previous service was not stopped" >&2; exit 1 ;;
esac
LEGACY_MISSING=0
if [ "$PHASE" = prepare ]; then
  # #733: the running service still writes this directory. prepare only compares its owner; the
  # chown, the write probe and the empty legacy directories belong to the activation.
  LOG_OWNER=$(log_owner)
  if [ "$LOG_OWNER" = "$RUN_UID:$RUN_GID" ]; then LOG_STATE=match; else LOG_STATE=mismatch; fi
  echo "[server] log directory owner $LOG_OWNER, runtime user $RUN_UID:$RUN_GID ($LOG_STATE)"
  for directory in "${GO_LEGACY_GENERATED_IMAGES_DIR:-}" "${GO_LEGACY_ASSET_CACHE_DIR:-}" \
    "${GO_LEGACY_THUMBNAIL_CACHE_DIR:-}" "${GO_LEGACY_INPUT_ASSETS_DIR:-}"; do
    if [ -n "$directory" ] && [ ! -d "$directory" ]; then LEGACY_MISSING=$((LEGACY_MISSING + 1)); fi
  done
elif [ "$PHASE" = activate ]; then
  # #733 F5: the running service still writes here. The chown, the write probe and the legacy
  # directories follow the stop (activate_log_dir); a rollback returns the previous owner.
  LOG_OWNER_BEFORE=$(log_owner)
  echo "[server] log directory owner $LOG_OWNER_BEFORE; the chown and the write probe follow the stop"
else
mkdir -p "$LOG_DIR_HOST"
if [ "$(id -u)" = 0 ]; then
  chown "$RUN_UID:$RUN_GID" "$LOG_DIR_HOST"
fi
chmod 0750 "$LOG_DIR_HOST"
if ! docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges:true \
  --user "$RUN_UID:$RUN_GID" --mount "type=bind,src=$LOG_DIR_HOST,dst=/probe" \
  --entrypoint /bin/sh "art-ai-go-production:$TAG" \
  -ec 'f=$(mktemp /probe/.write-check.XXXXXX); printf ok > "$f"; test -s "$f"; rm "$f"'; then
  echo "[server] log directory is not writable by the runtime user; previous service was not stopped" >&2
  exit 1
fi
# 自包含栈的空 legacy 兼容目录：由运行身份所有，供挂载与预检。
for directory in "${GO_LEGACY_GENERATED_IMAGES_DIR:-}" "${GO_LEGACY_ASSET_CACHE_DIR:-}" \
  "${GO_LEGACY_THUMBNAIL_CACHE_DIR:-}" "${GO_LEGACY_INPUT_ASSETS_DIR:-}"; do
  if [ -n "$directory" ] && [ ! -d "$directory" ]; then
    mkdir -p "$directory"
    if [ "$(id -u)" = 0 ]; then
      chown "$RUN_UID:$RUN_GID" "$directory"
    fi
    chmod 0750 "$directory"
  fi
done
fi

activate_log_dir() { # #733 F5: the default branch above, run by activate once the previous service is stopped
  mkdir -p "$LOG_DIR_HOST" || return 1
  if [ "$(id -u)" = 0 ]; then
    chown "$RUN_UID:$RUN_GID" "$LOG_DIR_HOST" || return 1
  fi
  chmod 0750 "$LOG_DIR_HOST" || return 1
  docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges:true \
    --user "$RUN_UID:$RUN_GID" --mount "type=bind,src=$LOG_DIR_HOST,dst=/probe" \
    --entrypoint /bin/sh "art-ai-go-production:$TAG" \
    -ec 'f=$(mktemp /probe/.write-check.XXXXXX); printf ok > "$f"; test -s "$f"; rm "$f"' || return 1
  for directory in "${GO_LEGACY_GENERATED_IMAGES_DIR:-}" "${GO_LEGACY_ASSET_CACHE_DIR:-}" \
    "${GO_LEGACY_THUMBNAIL_CACHE_DIR:-}" "${GO_LEGACY_INPUT_ASSETS_DIR:-}"; do
    if [ -n "$directory" ] && [ ! -d "$directory" ]; then
      mkdir -p "$directory" || return 1
      if [ "$(id -u)" = 0 ]; then
        chown "$RUN_UID:$RUN_GID" "$directory" || return 1
      fi
      chmod 0750 "$directory" || return 1
    fi
  done
}
restore_log_owner() { # #733 F5: a rolled-back activation gives the log directory back to the previous owner
  [ "$PHASE" = activate ] && [ "$(id -u)" = 0 ] || return 0
  case "${LOG_OWNER_BEFORE:-}" in
    "" | *[!0-9:]* | :* | *: | *:*:*) return 0 ;;
  esac
  if [ "$(log_owner)" != "$LOG_OWNER_BEFORE" ] && ! chown -R "$LOG_OWNER_BEFORE" "$LOG_DIR_HOST"; then
    echo "[server] WARNING: the log directory owner was not restored to $LOG_OWNER_BEFORE" >&2
  fi
}

# #206：本次启动写入的 DEBUG 标记必须出现在挂载的日志文件中，旧日志里的残留
# 标记不算。每次启动前记录行数；文件在发布期间滚动时退化为检查末尾。
LOG_FILE="$LOG_DIR_HOST/art-ai.log"
LOG_LINES_BEFORE=0
record_log_position() {
  LOG_LINES_BEFORE=0
  [ ! -f "$LOG_FILE" ] || LOG_LINES_BEFORE=$(wc -l <"$LOG_FILE" 2>/dev/null || echo 0)
}
verify_debug_log() {
  local file="$LOG_FILE" before="$LOG_LINES_BEFORE" current
  [ -f "$file" ] || { echo "[server] DEBUG log file is missing: $file" >&2; return 1; }
  current=$(wc -l <"$file" 2>/dev/null || echo 0)
  # #1291: not grep -q. It stops at the first match, tail then dies of SIGPIPE and
  # pipefail reports a healthy release as one without the marker.
  if [ "$current" -ge "$before" ]; then
    tail -n "+$((before + 1))" "$file" | grep '"marker":"debug-log-ready"' >/dev/null && return 0
  else
    tail -n 200 "$file" | grep '"marker":"debug-log-ready"' >/dev/null && return 0
  fi
  echo "[server] DEBUG content is missing from $file (LOG_LEVEL=debug must write to disk)" >&2
  return 1
}

if [ "$PHASE" = activate ]; then
  # #733: prepare ran the preflight with this very image (checked above); it does not expire.
  echo "[server] preflight: done by prepare for $TAG"
else
echo "[server] preflight"
# 预检的临时目录放在发布根下，不在主机 /tmp 留文件（主机只允许项目目录内写入）。
PREFLIGHT_TMP="$ROOT/tmp"
mkdir -p "$PREFLIGHT_TMP"
chmod 0711 "$PREFLIGHT_TMP"
TMPDIR="$PREFLIGHT_TMP" GO_PROD_PROJECT="$COMPOSE_PROJECT" bash "$APP/scripts/cutover-go-production.sh" preflight \
  --env-file "$RUNTIME_ENV" \
  --image-tag "$TAG" --source-commit "$SHA" --no-build 2>&1 | tail -1
fi

if [ "$PHASE" = prepare ]; then
  # #733: the record of this preparation, the only one kept. activate compares it with the host
  # (content, not time) before it stops anything; release-env.py validates every value it reads back.
  NOTES=$PREPARE_NOTES
  [ "$LOG_STATE" = match ] || NOTES="${NOTES:+$NOTES,}log-owner-mismatch"
  [ "$LEGACY_MISSING" = 0 ] || NOTES="${NOTES:+$NOTES,}legacy-dir-missing"
  # F1: the record binds the source tree and the configuration as well; activate recomputes them.
  APP_TREE_SHA=$(tree_sha "$ROOT/app.next") && RUNTIME_ENV_SHA=$(file_sha "$RUNTIME_ENV") &&
    EXTRA_COMPOSE_SHA=$(extra_compose_sha) || { echo "[server] prepare could not digest app.next or the configuration; nothing was stopped" >&2; exit 1; }
  STAGED=$(mktemp "$PREPARED.XXXXXX")
  {
    echo "tag=$TAG"
    echo "revision=$SHA"
    echo "release=$RELEASE_VERSION"
    echo "image_id=$IMAGE_ID"
    echo "image_layers_sha=$IMAGE_LAYERS_SHA"
    echo "previous_tag=$PHASE_RUNNING"
    echo "manifest_lines=$(wc -l <"$MANIFEST" | tr -d ' ')"
    echo "manifest_last=$(tail -n 1 "$MANIFEST")"
    echo "app_tree_sha=$APP_TREE_SHA"
    echo "runtime_env_sha=$RUNTIME_ENV_SHA"
    echo "extra_compose_sha=$EXTRA_COMPOSE_SHA"
    echo "log_owner=$LOG_STATE"
    echo "legacy_missing=$LEGACY_MISSING"
    echo "notes=$NOTES"
    echo "prepared_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  } >"$STAGED"
  chmod 600 "$STAGED"
  mv "$STAGED" "$PREPARED"
  rm -f "$PENDING"
  echo "[server] prepared $TAG (previous $PHASE_RUNNING); record $PREPARED; nothing was stopped or replaced"
  exit 0
fi

bootstrap_failed() { # $1=failing stage; there is no previous version to restore
  compose "$TAG" stop "$COMPOSE_SERVICE" >/dev/null 2>&1 || true
  fail_report "bootstrap-$1" none || true
  echo "[server] bootstrap $1; candidate stopped, data kept for inspection" >&2
  exit 1
}

BOOTSTRAP_UP_FLAGS=()
if [ "$DATA_MODE" = ephemeral ]; then
  BOOTSTRAP_UP_FLAGS=(--renew-anon-volumes)
fi
if [ "$BOOTSTRAP" = 1 ]; then
  echo "[server] bootstrap: no previous $COMPOSE_PROJECT instance, first start of $TAG"
  if ! start_fake_upstream; then
    bootstrap_failed fake-upstream-failed
  fi
  record_log_position
  if ! compose "$TAG" up -d --no-deps ${BOOTSTRAP_UP_FLAGS[@]+"${BOOTSTRAP_UP_FLAGS[@]}"} "$COMPOSE_SERVICE" 2>&1 | tail -1; then
    bootstrap_failed candidate-up-failed
  fi
  if ! wait_healthy 30; then
    bootstrap_failed unhealthy-after-up
  fi
  if ! verify_debug_log; then
    bootstrap_failed debug-log-missing
  fi
  if ! record_manifest; then
    bootstrap_failed manifest-write-failed
  fi
  write_compose_env || echo "[server] WARNING: compose.env not written" >&2
  retain_fake_upstream
  echo "[server] healthy — bootstrapped $TAG, manifest updated"
  exit 0
fi

OLD_TAG="$(docker inspect -f '{{.Config.Image}}' "$CONTAINER" 2>/dev/null |
  sed 's|^art-ai-go-production:||')"
if [ -z "$OLD_TAG" ]; then
  echo "[server] 旧实例 $CONTAINER 不存在，放弃发布（不新建生产实例）" >&2
  exit 1
fi
echo "[server] previous image tag=$OLD_TAG"

if [ "$DATA_MODE" = ephemeral ]; then
  # #28: no backup, no stop window. The candidate replaces the container with
  # fresh anonymous volumes; the old anonymous data volumes are removed after
  # success. Volumes of the previous container (empty on the first switch from
  # bind mounts) are recorded now, before the container is replaced.
  OLD_VOLUMES=()
  while IFS= read -r line; do
    [ -n "$line" ] && OLD_VOLUMES+=("$line")
  done < <(docker inspect -f '{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}} {{.Destination}}{{"\n"}}{{end}}{{end}}' "$CONTAINER" 2>/dev/null |
    awk '$2=="/app/data"||$2=="/app/storage"||$2=="/app/legacy-cache"||$2=="/app/legacy-thumbnails"{print $1}')

  ephemeral_rollback() { # $1=failing stage; previous image restarts on fresh data
    local stage="$1"
    echo "[server] $stage; restarting $OLD_TAG with fresh data" >&2
    if ! compose "$OLD_TAG" up -d --no-deps --renew-anon-volumes "$COMPOSE_SERVICE" 2>&1 | tail -1; then
      fail_report "rollback-start-failed" "$OLD_TAG" || true
      exit 1
    fi
    if wait_healthy 30; then
      fail_report "$stage" "$OLD_TAG" || true
      echo "[server] rolled back to $OLD_TAG with fresh data - healthy" >&2
    else
      fail_report "rollback-also-unhealthy" "$OLD_TAG" || true
      echo "[server] rollback target also unhealthy - manual intervention required" >&2
    fi
    exit 1
  }

  if ! start_fake_upstream; then
    fail_report "fake-upstream-failed" "$OLD_TAG" || true
    exit 1
  fi
  echo "[server] up $TAG (data_mode=ephemeral, upstream=${UPSTREAM_SHAPE:-live})"
  record_log_position
  if ! compose "$TAG" up -d --no-deps --renew-anon-volumes "$COMPOSE_SERVICE" 2>&1 | tail -1; then
    ephemeral_rollback "candidate-up-failed"
  fi
  if ! wait_healthy 30; then
    ephemeral_rollback "unhealthy-after-up"
  fi
  if ! verify_debug_log; then
    ephemeral_rollback "debug-log-missing"
  fi
  if ! record_manifest; then
    ephemeral_rollback "manifest-write-failed"
  fi
  write_compose_env || echo "[server] WARNING: compose.env not written" >&2
  retain_test_images
  retain_fake_upstream
  for volume in ${OLD_VOLUMES[@]+"${OLD_VOLUMES[@]}"}; do
    if ! docker volume rm "$volume" >/dev/null 2>&1; then
      echo "[server] WARNING: old data volume $volume was not removed; release remains successful" >&2
    fi
  done
  echo "[server] healthy - deployed $TAG (previous $OLD_TAG), manifest updated (data_mode=ephemeral)"
  exit 0
fi

if [ "$PHASE" = activate ]; then
  # #733 F1/F5, still before the stop: the source tree and the configuration are the ones the card
  # approved, and the previous image is there to roll back to.
  [ "$(extra_compose_sha)" = "$(prepared_value extra_compose_sha)" ] ||
    phase_refuse "the extra Compose file changed since prepare; prepare again"
  ROLLBACK_ID=$(image_identity "art-ai-go-production:$OLD_TAG" | cut -d' ' -f1 || true)
  RUNNING_ID=$(docker inspect -f '{{.Image}}' "$CONTAINER" 2>/dev/null || true)
  [ -n "$ROLLBACK_ID" ] && [ "$ROLLBACK_ID" = "$RUNNING_ID" ] ||
    phase_refuse "the rollback image art-ai-go-production:$OLD_TAG is missing or is not the image $CONTAINER runs (${RUNNING_ID:-unknown})"
fi
if [ "$PHASE" = activate ]; then
  # #733: one overwritten copy of the configuration this release starts with (no secrets leave the
  # host, nothing enters Git or a log); finish removes it after acceptance.
  if [ -L "$CONFIG_COPY" ] || ! rm -rf "$CONFIG_COPY" || ! mkdir -p "$CONFIG_COPY" || ! chmod 700 "$CONFIG_COPY" ||
    ! cp "$RUNTIME_ENV" "$CONFIG_COPY/runtime.env" ||
    { [ -f "$ROOT/production/compose.env" ] && ! cp "$ROOT/production/compose.env" "$CONFIG_COPY/compose.env"; } ||
    { [ -n "$EXTRA_COMPOSE_FILE" ] && ! cp "$EXTRA_COMPOSE_FILE" "$CONFIG_COPY/$(basename "$EXTRA_COMPOSE_FILE")"; } ||
    ! chmod 600 "$CONFIG_COPY"/*; then
    echo "[server] configuration copy failed; previous service was not stopped" >&2
    exit 1
  fi
fi

# Prepare a fresh backup destination while the previous service still runs.
# A repeated tag must not delete evidence from an earlier release attempt.
if ! mkdir -p "$BACKUP_DIR" || ! mkdir "$BACKUP_DIR/release-$TAG"; then
  fail_report "backup-setup-failed" "$OLD_TAG" || true
  echo "[server] backup setup failed; previous service was not stopped" >&2
  exit 1
fi
# Manual rollback reads this single-line scope file ("database" or "full").
if ! printf '%s\n' "$BACKUP_SCOPE" >"$BACKUP_DIR/release-$TAG/scope"; then
  fail_report "backup-setup-failed" "$OLD_TAG" || true
  echo "[server] backup scope metadata could not be written; previous service was not stopped" >&2
  exit 1
fi

if [ "$PHASE" = activate ]; then
  # #733: the prepared tree becomes app/ only now, right before the stop window; the previous
  # source stays as app.prev-<time> like after an ordinary source sync.
  PREVIOUS_APP="$ROOT/app.prev-$(date -u +%Y%m%dT%H%M%SZ)"
  if [ -e "$PREVIOUS_APP" ] || ! mv "$ROOT/app" "$PREVIOUS_APP"; then
    fail_report "app-swap-failed" "$OLD_TAG" || true
    echo "[server] app/ could not be moved aside; previous service was not stopped" >&2
    exit 1
  fi
  if ! mv "$ROOT/app.next" "$ROOT/app"; then
    mv "$PREVIOUS_APP" "$ROOT/app" || true
    fail_report "app-swap-failed" "$OLD_TAG" || true
    echo "[server] app.next could not become app/; previous service was not stopped" >&2
    exit 1
  fi
  APP="$ROOT/app"
  echo "[server] app.next is app/ now (previous source $PREVIOUS_APP)"
fi

restart_previous_unchanged() { # $1=failing stage; candidate has not written data
  local stage="$1"
  restore_log_owner
  if ! compose "$OLD_TAG" up -d --no-deps "$COMPOSE_SERVICE" >/dev/null; then
    fail_report "rollback-start-failed" "$OLD_TAG" || true
    echo "[server] previous service could not be restarted" >&2
    exit 1
  fi
  if ! wait_healthy 30; then
    fail_report "rollback-also-unhealthy" "$OLD_TAG" || true
    echo "[server] previous service is unhealthy after restart" >&2
    exit 1
  fi
  fail_report "$stage" "$OLD_TAG" || true
  echo "[server] $stage; previous service restored without changing data" >&2
  exit 1
}

# 停机窗口：先停唯一服务，保证 SQLite 与存储目录备份一致。
if ! release_capacity_check before-stop; then
  fail_report "capacity-before-stop" "$OLD_TAG" || true
  echo "[server] capacity check failed; previous service was not stopped" >&2
  exit 1
fi
if [ "$ALIGN_PROVIDER_KEYS" = 1 ]; then
  # #743 C: after every refusal before the stop, right before the stop command. The activated tree (app.next,
  # now app/, digest-checked) runs it; config-previous/runtime.env already holds the file as approved, so the
  # script's own backup is removed once its probes pass (--keep-backups 0: at most one configuration copy).
  # A failure leaves the previous service running and runtime.env restored (exit 3: not restored).
  ALIGN_SCRIPT="$APP/scripts/smoke/check-provider-keys.sh"
  ALIGN_CODE=0
  if [ ! -f "$ALIGN_SCRIPT" ]; then
    ALIGN_CODE=1
  else
    bash "$ALIGN_SCRIPT" --mode align --keep-backups 0 "$ROOT" || ALIGN_CODE=$?
  fi
  if [ "$ALIGN_CODE" != 0 ]; then
    if [ "$ALIGN_CODE" = 3 ]; then
      fail_report "provider-keys-restore-failed" "$OLD_TAG" || true
      echo "[server] provider key alignment failed; previous service was not stopped; runtime.env was NOT restored (compare it with its runtime.env.bak-keys-* copy)" >&2
    else
      fail_report "provider-keys-align-failed" "$OLD_TAG" || true
      echo "[server] provider key alignment failed; previous service was not stopped; runtime.env is as before" >&2
    fi
    exit 1
  fi
  echo "[server] provider keys aligned to the chat key"
fi
echo "[server] stop $COMPOSE_SERVICE"
if ! compose "$OLD_TAG" stop "$COMPOSE_SERVICE" >/dev/null; then
  restart_previous_unchanged "previous-stop-failed"
fi
if [ "$PHASE" = activate ] && ! activate_log_dir; then
  echo "[server] log directory is not writable by the runtime user; restarting the previous service" >&2
  restart_previous_unchanged "log-dir-not-writable"
fi

# Re-measure the quiesced source trees before consuming archive space.
if ! release_capacity_check before-backup; then
  restart_previous_unchanged "capacity-before-backup"
fi

echo "[server] backup -> ${BACKUP_DIR}/release-$TAG ($BACKUP_TARGETS_CSV)"
for target in "${BACKUP_TARGETS[@]}"; do
  if ! tar -C "$ROOT/production" -cf "$BACKUP_DIR/release-$TAG/$target.tar" "$target"; then
    restart_previous_unchanged "backup-failed"
  fi
done

restore_backup() {
  local target restore_stage="$BACKUP_DIR/release-$TAG/restore"
  release_capacity_check restore || return 1
  rm -rf "$restore_stage" || return 1
  mkdir -p "$restore_stage" || return 1
  # Extract and validate every archive before replacing any live directory.
  for target in "${BACKUP_TARGETS[@]}"; do
    tar -tf "$BACKUP_DIR/release-$TAG/$target.tar" >/dev/null || return 1
    tar -C "$restore_stage" -xf "$BACKUP_DIR/release-$TAG/$target.tar" || return 1
    [ -d "$restore_stage/$target" ] || return 1
  done
  for target in "${BACKUP_TARGETS[@]}"; do
    rm -rf "$ROOT/production/$target" || return 1
    mv "$restore_stage/$target" "$ROOT/production/$target" || return 1
  done
}

rollback_after_update() { # $1=failing stage
  local stage="$1"
  echo "[server] $stage — stopping candidate before data restore" >&2
  if ! compose "$TAG" stop "$COMPOSE_SERVICE" >/dev/null; then
    fail_report "candidate-stop-failed" "$OLD_TAG" || true
    echo "[server] candidate could not be stopped; data was not modified" >&2
    exit 1
  fi
  if ! restore_backup; then
    fail_report "backup-restore-failed" "$OLD_TAG" || true
    if [ "$BACKUP_SCOPE" = database ]; then
      echo "[server] database restore failed; service remains stopped for recovery; storage-go and web-data were not modified" >&2
    else
      echo "[server] backup restore failed; service remains stopped for recovery" >&2
    fi
    exit 1
  fi
  restore_log_owner
  if ! compose "$OLD_TAG" up -d --no-deps "$COMPOSE_SERVICE" 2>&1 | tail -1; then
    fail_report "rollback-start-failed" "$OLD_TAG" || true
    exit 1
  fi
  if wait_healthy 30; then
    fail_report "$stage" "$OLD_TAG" || true
    if [ "$BACKUP_SCOPE" = database ]; then
      echo "[server] restored database and rolled back to $OLD_TAG — healthy; candidate storage-go/web-data writes were kept (not a full rollback)" >&2
    else
      echo "[server] restored data and rolled back to $OLD_TAG — healthy" >&2
    fi
  else
    fail_report "rollback-also-unhealthy" "$OLD_TAG" || true
    echo "[server] rollback target also unhealthy — manual intervention required" >&2
  fi
  exit 1
}

if ! release_capacity_check before-up; then
  restart_previous_unchanged "capacity-before-up"
fi

echo "[server] up $TAG"
record_log_position
if ! compose "$TAG" up -d --no-deps "$COMPOSE_SERVICE" 2>&1 | tail -1; then
  rollback_after_update "candidate-up-failed"
fi

if wait_healthy 30; then
  if ! verify_debug_log; then
    rollback_after_update "debug-log-missing"
  fi
  # #733 F5: the container runs the approved image before the manifest names it.
  if [ "$PHASE" = activate ] && [ "$(docker inspect -f '{{.Image}}' "$CONTAINER" 2>/dev/null || true)" != "$IMAGE_ID" ]; then
    rollback_after_update "candidate-image-mismatch"
  fi
  if ! record_manifest; then
    rollback_after_update "manifest-write-failed"
  fi
  write_compose_env || echo "[server] WARNING: compose.env not written" >&2
  echo "[server] healthy — deployed $TAG (previous $OLD_TAG), manifest updated (backup_scope=$BACKUP_SCOPE)"
  retain_test_images
  retain_release_backups
  exit 0
fi

rollback_after_update "unhealthy-after-up"
