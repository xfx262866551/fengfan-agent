#!/usr/bin/env bash
# =============================================================================
# scripts/prod-healthcheck.sh — 风帆企业智能助手平台 · 生产健康巡检与磁盘水位告警脚本（任务137/#14/A17）
# =============================================================================
# 功能：
#   1. 巡检后端 /health 接口（HTTP 200 且响应包含 "status":"ok"）；
#   2. 巡检宿主机数据盘水位（默认阈值 DISK_THRESHOLD=85%）；
#   3. 任一指标异常时输出诊断日志并通过 DINGTALK_WEBHOOK_URL 发送钉钉群机器人告警。
#
# Crontab 挂载示例（每 5 分钟巡检一次）：
#   */5 * * * * cd /opt/fengfan && /bin/bash scripts/prod-healthcheck.sh >> /var/log/fengfan-healthcheck.log 2>&1
# =============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

if [[ -f "${REPO_ROOT}/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "${REPO_ROOT}/.env"
  set +a
fi

HEALTH_URL="${HEALTH_URL:-http://127.0.0.1:${APP_PORT:-8080}/health}"
HEALTH_TIMEOUT_SEC="${HEALTH_TIMEOUT_SEC:-8}"
DISK_MOUNT="${DISK_MOUNT:-/}"
DISK_THRESHOLD="${DISK_THRESHOLD:-85}"
DINGTALK_WEBHOOK_URL="${DINGTALK_WEBHOOK_URL:-}"
HOST_LABEL="$(hostname 2>/dev/null || echo 'fengfan-host')"

send_dingtalk_alert() {
  local title="$1"
  local detail="$2"
  if [[ -z "${DINGTALK_WEBHOOK_URL}" ]]; then
    return 0
  fi
  curl -fsSL -X POST "${DINGTALK_WEBHOOK_URL}" \
    -H 'Content-Type: application/json' \
    -d "{\"msgtype\":\"markdown\",\"markdown\":{\"title\":\"${title}\",\"text\":\"### ${title}\n- **主机**: ${HOST_LABEL}\n- **时间**: $(date '+%Y-%m-%d %H:%M:%S')\n${detail}\"}}" \
    >/dev/null 2>&1 || true
}

FAILURES=0
ALERT_DETAILS=""

# ── 1. 巡检 /health 端点 ────────────────────────────────────────────────────
HTTP_BODY="$(curl -fsSL --max-time "${HEALTH_TIMEOUT_SEC}" "${HEALTH_URL}" 2>/dev/null || true)"
if [[ -z "${HTTP_BODY}" ]] || ! echo "${HTTP_BODY}" | grep -q '"status"[[:space:]]*:[[:space:]]*"ok"'; then
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] ALERT: Health endpoint check failed (${HEALTH_URL}), response='${HTTP_BODY}'" >&2
  FAILURES=$((FAILURES + 1))
  ALERT_DETAILS="${ALERT_DETAILS}- **服务探活失败**: \`${HEALTH_URL}\` 无响应或未返回 ok\n"
else
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] OK: Health endpoint ${HEALTH_URL} is healthy."
fi

# ── 2. 巡检宿主机磁盘水位 ───────────────────────────────────────────────────
DISK_USAGE="$(df -P "${DISK_MOUNT}" 2>/dev/null | awk 'NR==2 {gsub(/%/,"",$5); print $5}')"
if [[ -n "${DISK_USAGE}" && "${DISK_USAGE}" =~ ^[0-9]+$ ]]; then
  if (( DISK_USAGE > DISK_THRESHOLD )); then
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] ALERT: Disk usage on '${DISK_MOUNT}' is ${DISK_USAGE}% (threshold: ${DISK_THRESHOLD}%)" >&2
    FAILURES=$((FAILURES + 1))
    ALERT_DETAILS="${ALERT_DETAILS}- **磁盘水位过高**: 挂载点 \`${DISK_MOUNT}\` 已用 **${DISK_USAGE}%**（告警阈值 ${DISK_THRESHOLD}%）\n"
  else
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] OK: Disk usage on '${DISK_MOUNT}' is ${DISK_USAGE}% (<= ${DISK_THRESHOLD}%)."
  fi
fi

if (( FAILURES > 0 )); then
  send_dingtalk_alert "【风帆告警】生产巡检发现 ${FAILURES} 项异常" "${ALERT_DETAILS}"
  exit 1
fi

exit 0
