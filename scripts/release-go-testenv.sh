#!/usr/bin/env bash
# Plinth 按环境发布的执行段 —— 本地执行，Agent 控制。入口是
# `python3 scripts/release-env.py release <环境名>`（docs/deployment.md），它从未纳入 Git 的
# deploy/local/environments.json 解析该环境的主机、发布根与栈参数后调用本脚本。
#
# 协议（2026-09-27 用户确认）：
#   - 不走 CI 发布；主机 CI 只做发布前的门禁验证。发布由 Agent 在本地驱动。
#   - 部署凭据只存在于本地（环境文件中的 ssh 目标免密可用）。
#   - 本入口只更新目标环境的单个 Plinth 服务；其他栈通过各自入口发布。
#   - 健康检查失败 → 自动回滚到上一镜像标签并在服务器留下失败报告；
#     构建与 preflight 失败则中止（旧实例未动，无需回滚）。
#   - 边界：普通发布不重跑 ETL、不改写 migration-ready.txt，也不
#     调用 cutover takeover（那是 prod 切换入口）；见 dev_ops.md 与
#     README-go.md「dev-test 后续普通发布」。
#   - 线上无法在线解决的问题：记录问题（本脚本输出 + 服务器报告文件），
#     回滚，回到本地修复后再次发布。
#
# 用法（通常由 release-env.py 调用）：
#   scripts/release-go-testenv.sh [--skip-source-sync]
# 前提：
#   - 待发布内容已推送：origin/main，或 release-env.py --branch 指定的版本分支、P0 分支；
#   - RELEASE_HOST 的 ssh 免密可用。
#
# 变量（release-env.py 按环境文件设置；本脚本不写死任何主机或路径）：
#   RELEASE_HOST / RELEASE_ROOT    目标主机（user@host）与发布根（必填）
#   RELEASE_REF                    发布的提交（缺省 origin/main）
#   RELEASE_SERVER_ENV             传给服务器段的栈参数（KEY=VALUE 空格分隔）
#   RELEASE_KEEP_SOURCE_SNAPSHOTS  成功后只保留最新 N 份 app.prev-*（缺省全保留）
#   RELEASE_SOURCE_TRANSFER        scp = 先在本地生成源码 tar，scp 到 <根>/releases/ 后解包并删除
#                                  （缺省经 ssh 管道直接解包）
#   RELEASE_TAG                    沿用的镜像 tag（#733，prod 的 prepare/activate/finish/discard 用 dev-test
#                                  测过的 tag，须指向同一 revision）；缺省按 revision 与当前时间生成
set -euo pipefail

HOST=${RELEASE_HOST:?RELEASE_HOST is required; release with scripts/release-env.py release <environment>}
REMOTE_ROOT=${RELEASE_ROOT:?RELEASE_ROOT is required; release with scripts/release-env.py release <environment>}
REF=${RELEASE_REF:-origin/main}
SERVER_ENV=${RELEASE_SERVER_ENV:-}
KEEP_SNAPSHOTS=${RELEASE_KEEP_SOURCE_SNAPSHOTS:-}
TRANSFER=${RELEASE_SOURCE_TRANSFER:-pipe}
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
case "$HOST" in
  *[!A-Za-z0-9_.@-]* | *@*@* | @* | *@) echo "[release] RELEASE_HOST must be user@host" >&2; exit 1 ;;
esac
case "$REMOTE_ROOT" in
  /*) ;;
  *) echo "[release] RELEASE_ROOT must be an absolute path" >&2; exit 1 ;;
esac
case "$REMOTE_ROOT" in
  *[!A-Za-z0-9_./-]* | *..*) echo "[release] RELEASE_ROOT may only hold path characters" >&2; exit 1 ;;
esac
case "$SERVER_ENV" in
  *[!A-Za-z0-9_=./:,\ -]*) echo "[release] RELEASE_SERVER_ENV may only hold KEY=VALUE words" >&2; exit 1 ;;
esac
case "$TRANSFER" in
  pipe | scp) ;;
  *) echo "[release] RELEASE_SOURCE_TRANSFER must be pipe or scp" >&2; exit 1 ;;
esac
case "$KEEP_SNAPSHOTS" in
  '' | [1-9]) ;;
  *) echo "[release] RELEASE_KEEP_SOURCE_SNAPSHOTS must be 1-9" >&2; exit 1 ;;
esac

git fetch -q origin
SHA=$(git rev-parse "$REF^{commit}")
if [ -n "${RELEASE_TAG:-}" ]; then
  # #733: prod's prepare/activate keep the tag dev-test tested; it must name the same revision.
  if ! [[ "$RELEASE_TAG" =~ ^[0-9a-f]{7,40}-[0-9]{8}T[0-9]{6}Z$ ]] || [ "${SHA#"${RELEASE_TAG%%-*}"}" = "$SHA" ]; then
    echo "[release] RELEASE_TAG $RELEASE_TAG does not name revision $SHA" >&2
    exit 1
  fi
  TAG=$RELEASE_TAG
else
TAG="$(git rev-parse --short=7 "$SHA")-$(date -u +%Y%m%dT%H%M%SZ)"
fi
if [ "$REF" = origin/main ]; then
  echo "[release] main=$SHA tag=$TAG"
else
  echo "[release] host=$HOST revision=$SHA tag=$TAG"
fi

# 1) 同步源码（远端旧 app 目录保留为 app.prev-<时间戳>，供回查）
if [[ "${1:-}" != "--skip-source-sync" ]]; then
  if [ "$TRANSFER" = scp ]; then
    ARCHIVE=$(mktemp "${TMPDIR:-/tmp}/art-ai-source.XXXXXX")
    trap 'rm -f "$ARCHIVE"' EXIT
    git archive --format=tar -o "$ARCHIVE" "$SHA"
    ssh "$HOST" "mv $REMOTE_ROOT/app $REMOTE_ROOT/app.prev-\$(date -u +%Y%m%dT%H%M%SZ) 2>/dev/null || true; mkdir -p $REMOTE_ROOT/app $REMOTE_ROOT/releases"
    scp -q "$ARCHIVE" "$HOST:$REMOTE_ROOT/releases/source-$TAG.tar"
    ssh "$HOST" "tar -x -C $REMOTE_ROOT/app -f $REMOTE_ROOT/releases/source-$TAG.tar && rm -f $REMOTE_ROOT/releases/source-$TAG.tar"
  else
    ssh "$HOST" "mv $REMOTE_ROOT/app $REMOTE_ROOT/app.prev-\$(date -u +%Y%m%dT%H%M%SZ) 2>/dev/null || true; mkdir -p $REMOTE_ROOT/app"
    git archive "$SHA" | ssh "$HOST" "tar -x -C $REMOTE_ROOT/app"
  fi
fi

# 2) 服务器端：构建 → preflight → 备份 → Compose 更新 → 健康 → 镜像保留；失败自动回滚
# 同步同版 helper，--skip-source-sync 时也不依赖远端旧 app 中是否已有 helper。
# helper 放在发布根的 tmp/ 下，不写主机 /tmp（主机只允许项目目录内写入）。
# #733 F4: the copies carry the tag and this process ID, so two runs (a prepare and an activate, or two
# terminals) never execute each other's helper; the remote shell removes them when the steps end.
REMOTE_TMP="$REMOTE_ROOT/tmp"
REMOTE_STEPS="$REMOTE_TMP/art-ai-release-steps.$TAG.$$.sh"
REMOTE_RETAIN="$REMOTE_TMP/art-ai-retain-images.$TAG.$$.py"
# L3: copies left by an interrupted run go after a day; only these two prefixes, only in tmp/.
ssh "$HOST" "mkdir -p $REMOTE_TMP && chmod 0711 $REMOTE_TMP && find $REMOTE_TMP -maxdepth 1 -type f '(' -name 'art-ai-release-steps.*' -o -name 'art-ai-retain-images.*' ')' -mtime +0 -delete"
scp -q "$SCRIPT_DIR/release-server-steps.sh" "$HOST:$REMOTE_STEPS"
scp -q "$SCRIPT_DIR/retain-art-ai-images.py" "$HOST:$REMOTE_RETAIN"
ssh "$HOST" "${SERVER_ENV:+$SERVER_ENV }RETENTION_SCRIPT=$REMOTE_RETAIN bash $REMOTE_STEPS '$TAG' '$SHA' '$REMOTE_ROOT'; release_code=\$?; rm -f $REMOTE_STEPS $REMOTE_RETAIN; exit \$release_code"

# 3) 单版本主机：成功后只留最新 N 份源码快照（失败时上面已退出，不清理）。
if [ -n "$KEEP_SNAPSHOTS" ]; then
  ssh "$HOST" "cd $REMOTE_ROOT && ls -1d app.prev-[0-9]*T[0-9]*Z 2>/dev/null | sort | head -n -$KEEP_SNAPSHOTS | xargs -r rm -rf --"
fi
