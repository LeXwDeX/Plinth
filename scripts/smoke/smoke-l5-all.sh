#!/usr/bin/env bash
# L5 live-capability regression: run every smoke-l5-*.py in order and summarise.
# Costs real money; needs both live switches (--live and ART_AI_LIVE_ACK=1, #219) and a
# dev-test released live (release-env.py release dev-test --live-upstream). Run through
# the release tool so BASE, ADMIN_*, EXPECT_SHA and ART_AI_UPSTREAM_SHAPE are set:
#   ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- bash scripts/smoke/smoke-l5-all.sh --live [--report DIR]
# L5 runs locally only; it does not read runtime.env.
# 3D 脚本（2d-to-3d、three-view、split、canvas、3d-params、2d-split、agent-hard、budget、four-view-multiview）在真实目标上
# 另需 --live-issue N 与 --live-register 条目 ID（可重复）；没有声明时这些脚本各自拒绝，2D 与对话脚本照常跑。
set -u
cd "$(dirname "$0")" || exit 2
LIVE_ARGS=()
REPORT_ARGS=()
REGISTER_IDS=""
while [ $# -gt 0 ]; do
  case "$1" in
    --live) LIVE_ARGS=(--live); shift ;;
    --report) [ -n "${2:-}" ] || { echo "--report needs a directory" >&2; exit 2; }; REPORT_ARGS=(--report "$2"); shift 2 ;;
    # #1004：真实 3D 脚本须有 Issue「真实调用」小节的声明；经环境变量交给每个子脚本，2D 与对话脚本不看它们。
    --live-issue) [ -n "${2:-}" ] || { echo "--live-issue needs an Issue number" >&2; exit 2; }; export ART_AI_LIVE_ISSUE="$2"; shift 2 ;;
    --live-register) [ -n "${2:-}" ] || { echo "--live-register needs a register entry id" >&2; exit 2; }
      REGISTER_IDS="${REGISTER_IDS:+$REGISTER_IDS,}$2"; shift 2 ;;
    *) echo "unknown argument $1" >&2; exit 2 ;;
  esac
done
# The command line wins over an inherited ART_AI_LIVE_REGISTER (as in live_guard.py), never appends to it.
[ -z "$REGISTER_IDS" ] || export ART_AI_LIVE_REGISTER="$REGISTER_IDS"
python3 upstream_shape.py live-only "${LIVE_ARGS[@]+"${LIVE_ARGS[@]}"}" >/dev/null || exit 2

scripts=(chat-models astra-tools chat-wire 2d-to-3d parallel three-view split 2d-params canvas 3d-params 2d-split agent-hard budget)
# #417: the four-view chain needs a source picture (L5_FOUR_VIEW_IMAGE or --generate-image) and
# costs the most, so it joins the run only when the operator asks for it explicitly.
if [ "${L5_INCLUDE_FOUR_VIEW:-}" = "1" ]; then
  scripts+=(four-view-multiview)
fi
status=0
declare -a lines
for name in "${scripts[@]}"; do
  echo "##### smoke-l5-$name"
  log=$(mktemp)
  python3 "smoke-l5-$name.py" "${LIVE_ARGS[@]}" "${REPORT_ARGS[@]+"${REPORT_ARGS[@]}"}" 2>&1 | tee "$log"
  code=${PIPESTATUS[0]}
  summary=$(grep '^=== ' "$log" | tail -1)
  rm -f "$log"
  [ -n "$summary" ] || summary="=== smoke-l5-$name: no summary (exit $code) ==="
  lines+=("$summary")
  [ "$code" -eq 0 ] || status=1
done
echo
echo "##### L5 summary"
printf '%s\n' "${lines[@]}"
exit $status
