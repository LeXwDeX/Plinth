#!/usr/bin/env bash
# L2 真实模型链路探针（含小额付费生成；发布后按需跑，非每次必跑）。
#
# 批准方式（会话级，#702）：严格（manual）每一个付费步骤都等人工批准，2D 也一样；
# 审批（budget，无制作计划）只有文生 3D、图生 3D、换贴图等 3D 步骤等人工批准，2D
# 由策略直接批准（grant.decided_by 为 "policy:budget"）。本脚本分两部分，每个会话
# 开头都显式设好批准方式：
#
#   第一部分  2D 审批方式 = 策略批准（一张小额文生图，与改造前费用相同）
#             不出现待批准同意；任务 SUCCEEDED；批准来源为 policy；显示积分；
#             有 DB 读权限时核对 grant.decided_by = policy:budget。
#   第二部分  3D 严格方式 = 人工批准（AGT-12）
#             A、B 各自挂起在待批准同意，C 不冻结；拒绝 B 并断言零任务。
#             A 默认停止本轮（零费用、零任务）；设 L2_APPROVE_3D=1 才批准 A，
#             产生一次真实 3D 生成（约 25 积分）并断言 SUCCEEDED。
#             L2_APPROVE_3D=1 时 3D 模型在运行时从 /api/v1/offerings 选定，所以声明在选定模型之后、
#             任何会话与付费步骤之前按该模型的 Catalog 端点绑定核对（live_guard.py require --offering，
#             含 Tripo 附带的 POST /models/convert，#1022）；核对失败退出码 2、不创建会话、不批准。
#             批准那一步还要待批准卡是 text-to-3d、provider_id 与选定模型的 Provider 一致，且卡片的 model 就是选定模型
#             （卡片的 model 是 Offering 的 model_name，没有名称时是 model_id；清单里同样取 model_name，缺省 model_id），
#             否则不批准（#1037：Agent 无视会话锁定、换同一 Provider 的另一个模型时，这张卡不再被批准）。
#             对应不上就保守不批准：卡片没有 model，或选定模型的显示名在清单里对应不到唯一一个（选定模型有多个不同名称，
#             或同一 Provider 的另一个模型用了同一显示名）。
#
# LLM 噪声兜底：同意/任务未出现时重发消息最多两次再等。
# 用法（服务器上）: ART_AI_LIVE_ACK=1 ART_AI_SERVER_ROOT=<发布根> bash smoke-l2-livemodel.sh --live
#                   ART_AI_LIVE_ACK=1 L2_APPROVE_3D=1 bash smoke-l2-livemodel.sh --live   # 含付费 3D 生成
# 只能打到以 --live-upstream 发布的 dev-test（fake 形态拒绝，#219）。
# 可选环境变量: BASE、IMAGE_MODEL（默认 gpt-image-2.6-sunburst）、
#   SMOKE_3D_MODEL（默认取 /api/v1/offerings 中第一个可用推荐的文生 3D 模型）、
#   ART_AI_DB（SQLite 路径，用于核对 decided_by；服务器上缺省为 $ART_AI_SERVER_ROOT/production/data/art-ai.db）、
#   S2_TMP（临时文件目录，缺省 /tmp）。
# 凭据：服务器上读 production/runtime.env；本地用 ADMIN_* 环境变量。数据保留不清理。
set -u
# #219：真实上游，需 --live 与 ART_AI_LIVE_ACK=1 双重开关，且目标须为 live 形态发布；
# 缺省或只设一半时拒绝（退出码 2）。upstream_shape.py 与本脚本同目录。
LIVE_ARG=""
for argument in "$@"; do [ "$argument" = --live ] && LIVE_ARG=--live; done
# #1032：下方把本脚本的参数原样转交 live_guard.py require；守卫的 --register（换登记表，仅供测试）不对本脚本开放，
# 否则一张把已 real 条目写成 gap 的登记表就能绕过「一个 API 只走一次」。
for argument in "$@"; do
  case "$argument" in
    --register|--register=*)
      echo "refusing to run: --register is the guard's test-only option (#1032); this script reads the repository's register.json" >&2
      exit 2 ;;
  esac
done
python3 "$(cd "$(dirname "$0")" && pwd)/upstream_shape.py" live-only $LIVE_ARG >/dev/null || exit 2
# #1004、#1022：L2_APPROVE_3D=1 会产生一次真实 3D 生成，必须有 Issue「真实调用」小节的声明
# （--live-issue N 与 --live-register 条目 ID，或 ART_AI_LIVE_ISSUE / ART_AI_LIVE_REGISTER）。3D 模型在运行时
# 才选定，开跑前无法绑定端点，所以核对放在选定模型之后（见下方 GUARD），缺失或不覆盖该模型的端点即拒绝
# （退出码 2）。只做 2D 与对话（不设 L2_APPROVE_3D）不受此限。
HERE="$(cd "$(dirname "$0")" && pwd)"
# 临时文件目录（#1022）：缺省 /tmp；同机并行运行（含单测）时设 S2_TMP 为各自的私有目录，免得互相覆盖。
T="${S2_TMP:-/tmp}"
BASE="${BASE:-http://127.0.0.1:13333}"
IMAGE_MODEL="${IMAGE_MODEL:-gpt-image-2.6-sunburst}"
ART_AI_DB="${ART_AI_DB:-${ART_AI_SERVER_ROOT:+$ART_AI_SERVER_ROOT/production/data/art-ai.db}}"
PASS=0; FAIL=0
ok()  { echo "PASS: $1"; PASS=$((PASS+1)); }
bad() { echo "FAIL: $1"; FAIL=$((FAIL+1)); }
req() { local out="$1"; shift; curl -s -o "$out" -w "%{http_code}" "$@"; }

# 服务器上运行时以 ART_AI_SERVER_ROOT=<该环境发布根> 读取本栈 runtime.env（仓库不写死路径）。
if [ -n "${ART_AI_SERVER_ROOT:-}" ] && [ -f "$ART_AI_SERVER_ROOT/production/runtime.env" ] && [ -z "${ADMIN_USERNAME:-}" ]; then
  set -a; . "$ART_AI_SERVER_ROOT/production/runtime.env"; set +a
fi
C=$(req "$T/s2.json" -X POST "$BASE/api/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"${ADMIN_USERNAME:-}\",\"password\":\"${ADMIN_PASSWORD:-}\"}" -c "$T/s2-cookies.txt")
[ "$C" = 200 ] && ok "login" || { bad "login ($C)"; exit 1; }
J="$T/s2-cookies.txt"
req "$T/s2-schema.json" "$BASE/api/v1/schema" -b "$J" >/dev/null
# The approval decision member is Schema data (chat.api.fields.decision, #120): the server reads
# the same declaration, so the body is built from the public schema like the browser builds it.
decision_body() { # approve|deny -> {"<member>": "<decision>"}; empty when the Schema declares none
  python3 -c 'import json,sys
d=json.load(open(sys.argv[1])); d=d.get("schema", d)
m=((d.get("chat") or {}).get("api") or {}).get("fields",{}).get("decision")
sys.exit(1) if not m else print(json.dumps({m: sys.argv[2]}))' "$T/s2-schema.json" "$1" 2>/dev/null
}

mk() { # 创建会话，失败重试一次
  local sid=""
  for attempt in 1 2; do
    local status
    status=$(req "$T/s2-s.json" -X POST "$BASE/api/chat/sessions" -H 'Content-Type: application/json' -H "Origin: $BASE" \
      -b "$J" -d "{\"title\":\"$1-$attempt\"}")
    case "$status" in 2[0-9][0-9]) ;; *) continue ;; esac
    sid=$(python3 -c "import json;print(json.load(open('$T/s2-s.json')).get('id',''))" 2>/dev/null)
    [ -n "$sid" ] && break
    sleep 2
  done
  echo "$sid"
}
set_mode() { # $1=session $2=auto|budget|manual；返回 0 仅当服务端回读与请求一致
  local status mode
  status=$(req "$T/s2-mode.json" -X PUT "$BASE/api/v1/chat/sessions/$1/approval" \
    -H 'Content-Type: application/json' -H "Origin: $BASE" -b "$J" -d "{\"approvalMode\":\"$2\"}")
  mode=$(python3 -c "import json;print(json.load(open('$T/s2-mode.json')).get('approvalMode',''))" 2>/dev/null)
  [ "$status" = 200 ] && [ "$mode" = "$2" ]
}
send() { # $1=session $2=content $3=domain(image|model-3d) $4=model
  local status
  status=$(req "$T/s2-m.json" -X POST "$BASE/api/chat/sessions/$1/messages" \
    -H 'Content-Type: application/json' -H "Origin: $BASE" -b "$J" \
    -d "{\"content\":\"$2\",\"creative_domain\":\"$3\",\"ai_model\":\"$4\"}")
  case "$status" in 2[0-9][0-9]) ;; *) return 1 ;; esac
  python3 -c "import json;print(json.load(open('$T/s2-m.json')).get('messageId',''))" 2>/dev/null
}
# 批准卡片（2026-10 起）独立于轮次保存，Stop 后仍可决定；旧的 /api/v1/agent/consent
# 轮次挂起状态不再反映它。这里读会话的待批准卡片，决定走任务授权接口。
pending_list() { # $1=session → "$T/s2-cs.json"；读取失败返回非零
  [ "$(req "$T/s2-cs.json" "$BASE/api/v1/chat/sessions/$1/pending-approvals" -b "$J")" = 200 ]
}
consent_state() { # $1=session → pending|none|error
  pending_list "$1" || { echo error; return; }
  python3 -c "
import json
items=(json.load(open('$T/s2-cs.json')) or {}).get('items') or []
print('pending' if any(i.get('status') == 'pending' for i in items) else 'none')
" 2>/dev/null || echo error
}
pending_cards() { # $1=session → 每行 "request_id capability provider_id"（服务端按最新在前）
  pending_list "$1" || return 0
  python3 -c "
import json
for i in (json.load(open('$T/s2-cs.json')) or {}).get('items') or []:
    if i.get('status') == 'pending':
        print(i.get('request_id',''), i.get('capability',''), i.get('provider_id',''))" 2>/dev/null
}
card_model() { # $1=session $2=request_id → 这张待批准卡的 model（卡片没有 model 或读取失败时为空）
  pending_list "$1" || return 0
  python3 - "$2" "$T/s2-cs.json" <<'PYEOF' 2>/dev/null
import json, sys
for i in (json.load(open(sys.argv[2])) or {}).get('items') or []:
    if i.get('request_id') == sys.argv[1] and i.get('status') == 'pending':
        print(i.get('model') or '')
PYEOF
}
approve_consent() { # session request_id true|false：只决定这一张卡片，先确认它仍待批准
  local scope="$1" request_id="$2" approved="$3" decision=deny cap
  [ -n "$request_id" ] || return 1
  cap=$(pending_cards "$scope" | awk -v id="$request_id" '$1 == id { print $2 }')
  [ -n "$cap" ] || return 1
  if [ "$approved" = true ]; then
    # 只批准文生 3D / 图生 3D；别的能力一律不批准。
    case "$cap" in text-to-3d|image-to-3d) decision=approve ;; *) return 1 ;; esac
  fi
  local status
  status=$(req "$T/s2-decision.json" -X PUT "$BASE/api/v1/tasks/grants/$request_id" \
    -H 'Content-Type: application/json' -H "Origin: $BASE" -b "$J" \
    -d "$(decision_body "$decision")")
  case "$status" in 2[0-9][0-9]) return 0 ;; *) return 1 ;; esac
}
deny_all() { # $1=session：拒绝会话里所有待批准卡片（免费）；全部拒绝成功返回 0
  local rc=0 r
  for r in $(pending_cards "$1" | cut -d' ' -f1); do approve_consent "$1" "$r" false || rc=1; done
  return $rc
}

task_state() { # $1=session → 最新任务状态（无任务为 none）
  req "$T/s2-t.json" "$BASE/api/v1/tasks?session_id=$1&limit=5" -b "$J" >/dev/null
  python3 -c "
import json
d=json.load(open('$T/s2-t.json'))
ts=d.get('tasks') or d.get('data') or []
print(ts[0].get('state','none') if ts else 'none')" 2>/dev/null
}
task_count() { # $1=session
  req "$T/s2-t.json" "$BASE/api/v1/tasks?session_id=$1&limit=5" -b "$J" >/dev/null
  python3 -c "
import json
d=json.load(open('$T/s2-t.json'))
print(len(d.get('tasks') or d.get('data') or []))" 2>/dev/null
}

# 3D 模型取自运行时 Offering 清单（Schema 声明 + 可用性）：可用、推荐、无额外
# 计费上限的第一个文生 3D 模型；SMOKE_3D_MODEL 可覆盖。
M3D="${SMOKE_3D_MODEL:-}"
if [ -z "$M3D" ] || [ "${L2_APPROVE_3D:-}" = 1 ]; then
  rm -f "$T/s2-off.json"
  C=$(req "$T/s2-off.json" "$BASE/api/v1/offerings?capability=text-to-3d" -b "$J")
  # 运行时绑定只能按本次读到的清单做：读取失败时不沿用上一轮留下的文件（#1022）。
  if [ "${L2_APPROVE_3D:-}" = 1 ] && [ "$C" != 200 ]; then
    echo "refusing to run: L2_APPROVE_3D=1 but the text-to-3d Offerings cannot be read (HTTP $C); the declaration cannot be bound" >&2
    exit 2
  fi
fi
if [ -z "$M3D" ]; then
  M3D=$(python3 - "$T/s2-off.json" <<'PYEOF' 2>/dev/null
import json, sys
offs = [o for o in json.load(open(sys.argv[1])).get('offerings', []) if o.get('available')]
safe = [o for o in offs if o.get('recommended') and (o.get('maximum_estimated_credits') or 0) <= (o.get('estimated_credits') or 0)]
print(((safe or offs or [{}])[0]).get('model_id', ''))
PYEOF
)
fi

# GUARD（#1022）：L2_APPROVE_3D=1 时，选定的 3D 模型对应的 Offering（同一 model_id 的全部可用文生 3D Offering）
# 逐个按 Catalog 端点绑定核对在声明内；核对失败退出码 2，此时还没创建任何会话、没有任何批准。
M3D_OFFERINGS=""
if [ "${L2_APPROVE_3D:-}" = 1 ]; then
  M3D_OFFERINGS=$(python3 - "$M3D" "$T/s2-off.json" <<'PYEOF' 2>/dev/null
import json, sys
offs = json.load(open(sys.argv[2])).get('offerings', [])
print(' '.join(o['id'] for o in offs if o.get('available') and o.get('id') and sys.argv[1] and o.get('model_id') == sys.argv[1]))
PYEOF
)
  GUARD_OFFERINGS=""
  for o in $M3D_OFFERINGS; do GUARD_OFFERINGS="$GUARD_OFFERINGS --offering $o"; done
  if [ -z "$GUARD_OFFERINGS" ]; then
    echo "refusing to run: L2_APPROVE_3D=1 but no available text-to-3d Offering matches the 3D model '$M3D'; the declaration cannot be bound" >&2
    exit 2
  fi
  GUARD_OUT=$(python3 "$HERE/live_guard.py" require $GUARD_OFFERINGS "$@") || exit 2
  # 守卫对 2D 或非 3D 上游的 Offering 返回 0 但什么都没绑定（stdout 没有声明行）：此时不设 M3D_PROVIDER，
  # 后面任何卡片都不批准，避免未经绑定核对的 3D 被批准。
  # 待批准卡的 provider_id 是 Offering 的 provider_id，所以取清单里的 provider_id（缺省时才退回 ID 前缀）。
  M3D_PROVIDER=""
  M3D_MODEL_NAME=""
  case "$GUARD_OUT" in
    "declared in Issue"*)
      M3D_PROVIDER=$(python3 - "$M3D" "$T/s2-off.json" <<'PYEOF' 2>/dev/null
import json, sys
offs = json.load(open(sys.argv[2])).get('offerings', [])
found = {o.get('provider_id') or o['id'].split('/')[0] for o in offs
         if o.get('available') and o.get('id') and o.get('model_id') == sys.argv[1]}
print(found.pop() if len(found) == 1 else '')
PYEOF
)
      # 待批准卡的 model 是 Offering 的 model_name（没有时 model_id），服务端按请求语言本地化，清单用同一会话读取、同一口径。
      # 显示名对应不到唯一模型时留空（不批准）：选定模型有多个不同名称，或同一 Provider 的另一个模型用了同一显示名。
      M3D_MODEL_NAME=$(python3 - "$M3D" "$T/s2-off.json" <<'PYEOF' 2>/dev/null
import json, sys
offs = [o for o in json.load(open(sys.argv[2])).get('offerings', []) if o.get('id')]
shown = lambda o: o.get('model_name') or o.get('model_id') or ''
provider = lambda o: o.get('provider_id') or o['id'].split('/')[0]
mine = [o for o in offs if o.get('available') and o.get('model_id') == sys.argv[1]]
names = {shown(o) for o in mine}
name = names.pop() if len(names) == 1 else ''
rivals = {shown(o) for o in offs if o.get('model_id') != sys.argv[1] and provider(o) in {provider(m) for m in mine}}
print('' if name in rivals else name)
PYEOF
)
      ;;
  esac
fi

# ---------------------------------------------------------------------------
# 第一部分：2D 在审批方式下由策略批准（一张小额文生图；严格方式下 2D 也出卡，#702）
# ---------------------------------------------------------------------------
echo "--- part 1: 2D in budget (review) mode is approved by policy"
S2D=$(mk "smoke2-2D")
[ -n "$S2D" ] || { bad "2D session"; exit 1; }
set_mode "$S2D" budget && ok "2D session set to budget ($S2D)" || { bad "set budget mode (2D)"; exit 1; }
send "$S2D" "请使用已选择的 $IMAGE_MODEL 模型调用 refine_image，生成一只橘猫简笔画；直接调用生成工具。" image "$IMAGE_MODEL" >/dev/null \
  || { bad "2D message request failed"; exit 1; }

SAW_PENDING=0; P1=timeout; nudges=0; dl=$((SECONDS+300)); t0=$SECONDS
while [ $SECONDS -lt $dl ]; do
  [ "$(consent_state "$S2D")" = "pending" ] && { SAW_PENDING=1; P1=pending; break; }
  ST=$(task_state "$S2D")
  case "$ST" in
    SUCCEEDED) P1=ok; break ;;
    FAILED|CANCELED) P1="task-$ST"; break ;;
  esac
  # LLM 噪声：长时间既无任务也无同意 → 重发一次（最多两次）
  if [ "$ST" = none ] && [ $nudges -lt 2 ] && [ $((SECONDS - t0)) -gt $(((nudges+1)*70)) ]; then
    nudges=$((nudges+1))
    send "$S2D" "请立即使用已选择的 $IMAGE_MODEL 模型调用 refine_image，生成一只橘猫简笔画；直接调用生成工具。" image "$IMAGE_MODEL" >/dev/null
  fi
  sleep 4
done
[ "$SAW_PENDING" = 0 ] && ok "2D: no pending consent in budget mode" \
  || bad "2D: a consent became pending in budget mode (2D must be approved by policy)"
case "$P1" in
  ok) ok "2D: task SUCCEEDED without a person" ;;
  pending) bad "2D: waiting on a human instead of running — 策略未批准 2D" ;;
  *) bad "2D: task not SUCCEEDED ($P1)" ;;
esac

# 批准来源与积分：消息工具调用的 approvalSource / estimatedCredits，会话累计积分
if [ "$P1" = ok ]; then
  req "$T/s2-msgs.json" "$BASE/api/chat/sessions/$S2D/messages?limit=20" -b "$J" >/dev/null
  SRC=$(python3 - "$T/s2-msgs.json" <<'PYEOF' 2>/dev/null
import json, sys
msgs = json.load(open(sys.argv[1]))
msgs = msgs.get('messages', []) if isinstance(msgs, dict) else msgs  # limit 返回 {messages, next_cursor}
src, credits = '', 0
for m in msgs if isinstance(msgs, list) else []:
    try:
        calls = json.loads(m.get('toolCalls') or '[]')
    except ValueError:
        continue
    for c in calls:
        if c.get('approvalSource'):
            src = c['approvalSource']
            credits = c.get('estimatedCredits') or credits
print(f"{src}|{credits}")
PYEOF
)
  [ "${SRC%%|*}" = policy ] && ok "2D: approval source = policy" || bad "2D: approval source '${SRC%%|*}' (expected policy)"
  [ "${SRC##*|}" -gt 0 ] 2>/dev/null && ok "2D: step credits shown (${SRC##*|})" || bad "2D: step credits missing"
  req "$T/s2-ap.json" "$BASE/api/v1/chat/sessions/$S2D/approval" -b "$J" >/dev/null
  CRED=$(python3 -c "import json;d=json.load(open('$T/s2-ap.json'));print(d.get('approvalMode',''),d.get('estimatedCredits',0))" 2>/dev/null)
  case "$CRED" in
    "budget "[1-9]*) ok "2D: session still budget, accumulated credits=${CRED#budget }" ;;
    *) bad "2D: session approval state '$CRED' (expected budget with credits > 0)" ;;
  esac
  # grant.decided_by 只在库里；有读权限就核对，没有就明说跳过
  DECIDED=$(python3 - "$ART_AI_DB" "$S2D" <<'PYEOF' 2>/dev/null
import sqlite3, sys
try:
    con = sqlite3.connect(f"file:{sys.argv[1]}?mode=ro", uri=True, timeout=3)
    rows = con.execute("SELECT decided_by FROM execution_grants WHERE session_id=?", (sys.argv[2],)).fetchall()
    print(",".join(sorted({r[0] or '' for r in rows})) if rows else "NOROWS")
except Exception:
    print("UNREADABLE")
PYEOF
)
  case "$DECIDED" in
    policy:budget) ok "2D: grant decided_by = policy:budget" ;;
    UNREADABLE|"") echo "SKIP: grant decided_by not verified (database not readable at $ART_AI_DB)" ;;
    NOROWS) bad "2D: no execution grant row for the session" ;;
    *) bad "2D: grant decided_by '$DECIDED' (expected policy:budget)" ;;
  esac
fi

# ---------------------------------------------------------------------------
# 第二部分：3D 在手工方式下等待人工批准（AGT-12）
# ---------------------------------------------------------------------------
echo "--- part 2: 3D in manual mode waits for a human"
if [ -z "$M3D" ]; then
  bad "no available text-to-3d model in /api/v1/offerings — 3D 部分无法执行"
  echo "=== SMOKE-L2 PASS=$PASS FAIL=$FAIL ==="
  exit 1
fi
echo "3D model: $M3D"
SA=$(mk "smoke2-A"); SB=$(mk "smoke2-B"); SC=$(mk "smoke2-C")
[ -n "$SA" ] && [ -n "$SB" ] && [ -n "$SC" ] && ok "3 sessions (A=$SA B=$SB C=$SC)" || { bad "sessions"; exit 1; }
for s in "$SA" "$SB"; do
  set_mode "$s" manual || { bad "set manual mode ($s)"; exit 1; }
done
ok "A/B set to manual"
# #1022：会批准 A 时，像人一样在模型选择器里选定这个 3D 模型（只有这一步才绑定 3D 工具），
# 让 Agent 用的就是上面已按端点绑定核对过的模型。
if [ "${L2_APPROVE_3D:-}" = 1 ]; then
  C=$(req "$T/s2-lock.json" -X PUT "$BASE/api/v1/chat/sessions/$SA/model3d" \
    -H 'Content-Type: application/json' -H "Origin: $BASE" -b "$J" -d "{\"explicit_model_3d\":\"$M3D\"}")
  case "$C" in 2[0-9][0-9]) ok "A: 3D model locked to the bound model $M3D" ;; *) bad "A: lock 3D model ($C)"; exit 1 ;; esac
fi

# Trigger the generation tool itself so the pending consent is bound to its exact prepared input.
wait_consent() { # $1=session $2=nudge content
  local dl=$((SECONDS+180)); local nudges=0
  while [ $SECONDS -lt $dl ]; do
    [ "$(consent_state "$1")" = "pending" ] && return 0
    sleep 3
    if [ $nudges -lt 2 ] && [ $((SECONDS - dl + 180)) -gt $((nudges*60+45)) ]; then
      nudges=$((nudges+1))
      send "$1" "$2" model-3d "$M3D" >/dev/null
    fi
  done
  [ "$(consent_state "$1")" = "pending" ]
}
consent_card() { # $1=session → 最新一张待批准卡片的 "request_id capability provider_id"
  pending_cards "$1" | head -n 1
}
NUDGE_A="请立即使用已选择的 $M3D 模型调用 create_model_3d，生成一个简单的木凳；直接调用生成工具以准备本次确切输入；不要在未获批准前提交生成。"
NUDGE_B="请立即使用已选择的 $M3D 模型调用 create_model_3d，生成一个简单的花瓶；直接调用生成工具以准备本次确切输入；不要在未获批准前提交生成。"

# 顺序化挂起（降低并发限流噪声）：A 挂起后再发 B，双挂起就绪后发 C
send "$SA" "$NUDGE_A" model-3d "$M3D" >/dev/null || { bad "A message request failed"; exit 1; }
A_CAP=""; A_REQ=""; A_PROV=""; A_MODEL=""
if wait_consent "$SA" "$NUDGE_A"; then
  read -r A_REQ A_CAP A_PROV <<< "$(consent_card "$SA")"
  A_MODEL=$(card_model "$SA" "$A_REQ")
  case "$A_CAP" in
    text-to-3d|image-to-3d) ok "A suspended on a 3D consent" ;;
    *) bad "A pending consent is not a 3D generation ($A_CAP)" ;;
  esac
else
  bad "A consent pending"
fi
send "$SB" "$NUDGE_B" model-3d "$M3D" >/dev/null || { bad "B message request failed"; exit 1; }
if wait_consent "$SB" "$NUDGE_B"; then
  read -r B_REQ B_CAP B_PROV <<< "$(consent_card "$SB")"
  case "$B_CAP" in
    text-to-3d|image-to-3d) ok "B suspended on a 3D consent" ;;
    *) bad "B pending consent is not a 3D generation ($B_CAP)" ;;
  esac
else
  bad "B consent pending"
fi
A_SUSPENDED=$( [ "$(consent_state "$SA")" = "pending" ] && echo 1 || echo 0 )

# 核心：双挂起下 C 立即响应
send "$SC" "1加1等于几？直接回答数字" image "$IMAGE_MODEL" >/dev/null
COK=0; dl=$((SECONDS+120))
while [ $SECONDS -lt $dl ]; do
  req "$T/s2-msgs.json" "$BASE/api/chat/sessions/$SC/messages?limit=3" -b "$J" >/dev/null
  python3 -c "
import json
msgs=json.load(open('$T/s2-msgs.json'))
msgs=msgs.get('messages', []) if isinstance(msgs, dict) else msgs  # limit 返回 {messages, next_cursor}
last=[m for m in msgs if m.get('role')=='assistant'][-1] if msgs else {}
exit(0 if (last.get('content') or '').strip() else 1)
" 2>/dev/null && { COK=1; break; }
  sleep 3
done
[ "$COK" = 1 ] && ok "C responded while A/B suspended" || bad "C frozen (A_suspended=$A_SUSPENDED)"

# A：L2_APPROVE_3D=1 才批准（一次真实 3D 生成）；否则停止本轮，零任务零费用。
# 只批准确认过是 text-to-3d 的待批准同意（见下）；别的能力一律不批准。
if [ "$(consent_state "$SA")" = "pending" ]; then
  # 卡片的 provider_id 须是已绑定核对的那个 Provider（#1022）：Agent 换了别家的 3D 模型就不批准。
  # 卡片的 model 也须是选定模型（#1037）：同一 Provider 的另一个文生 3D 模型绑定的端点未必相同，不批准。
  # 运行时绑定只核对了文生 3D Offering 的端点，所以只批准 text-to-3d 卡；图生 3D 的创建端点没有绑定，不批准。
  if [ "${L2_APPROVE_3D:-}" = 1 ] && [ "$A_CAP" = text-to-3d ] \
      && [ -n "${M3D_PROVIDER:-}" ] && [ "$A_PROV" = "$M3D_PROVIDER" ] \
      && [ -n "${M3D_MODEL_NAME:-}" ] && [ "$A_MODEL" = "$M3D_MODEL_NAME" ]; then
    approve_consent "$SA" "$A_REQ" true || { bad "A approval request failed"; exit 1; }
    deny_all "$SA"
    dl=$((SECONDS+1200)); A_OK=0
    while [ $SECONDS -lt $dl ]; do
      ST=$(task_state "$SA")
      [ "$ST" = SUCCEEDED ] && { A_OK=1; break; }
      case "$ST" in FAILED|CANCELED) break ;; esac
      sleep 8
    done
    [ "$A_OK" = 1 ] && ok "A 3D generation SUCCEEDED (L2_APPROVE_3D=1)" || bad "A 3D generation not SUCCEEDED (state=$ST)"
  else
    C=$(req "$T/s2.json" -X POST "$BASE/api/chat/sessions/$SA/turn/cancel" -H "Origin: $BASE" -b "$J")
    if [ "${L2_APPROVE_3D:-}" = 1 ]; then
      [ "$C" = 200 ] && ok "A canceled: pending consent is '$A_CAP' of '$A_PROV' model '$A_MODEL', not a text-to-3d generation of the bound model '${M3D_MODEL_NAME:-}' of Provider '${M3D_PROVIDER:-}', so it was not approved" || bad "A cancel ($C)"
    else
      [ "$C" = 200 ] && ok "A canceled instead of approved (set L2_APPROVE_3D=1 to run the paid 3D generation)" || bad "A cancel ($C)"
    fi
    deny_all "$SA"
    sleep 5
    NA=$(task_count "$SA")
    [ "$NA" = 0 ] && ok "A produced no task after cancel and deny" || bad "A produced $NA task(s) after cancel"
  fi
else
  bad "A not pending at decision time — skip A decision"
  # 没有待批准同意却有任务：Agent 多半误调用了 2D 工具（手工方式下由策略批准，已扣费）
  NA=$(task_count "$SA")
  [ "$NA" = 0 ] && ok "A produced no task" || bad "A produced $NA task(s) without a pending consent — 多半误调用了 2D 工具，已产生付费任务"
fi

# B 拒绝 → 零任务（仅当 B 挂起；否则 zero-task 断言自然成立但标记 skip）
if [ "$(consent_state "$SB")" = "pending" ]; then
  deny_all "$SB" || { bad "B denial request failed"; exit 1; }
else
  echo "SKIP: B was not suspended; deny skipped"
fi
sleep 20
NT=$(task_count "$SB")
[ "$NT" = "0" ] && ok "B produced no task after deny" || bad "B produced $NT task(s)"

echo "=== SMOKE-L2 PASS=$PASS FAIL=$FAIL ==="
[ "$FAIL" = 0 ] && exit 0 || exit 1
