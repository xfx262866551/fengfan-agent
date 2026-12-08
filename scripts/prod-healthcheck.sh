#!/usr/bin/env bash
# =============================================================================
# scripts/prod-healthcheck.sh — 风帆企业智能助手平台 · 生产深度就绪巡检与磁盘水位告警脚本（任务137/226/#14/A17/A132）
# =============================================================================
# 功能：
#   1. 安全逐行解析 .env（禁止裸 source .env 命令注入）；
#   2. 巡检后端 /health/ready 深度就绪接口（校验 PostgreSQL + Redis 连通性，HTTP 200 且响应包含 "status":"ok"）；
#   3. 巡检宿主机数据盘水位（默认阈值 DISK_THRESHOLD=85%）；
#   4. 任一指标异常时输出诊断日志并通过安全 JSON 编码向 DINGTALK_WEBHOOK_URL 发送钉钉群机器人告警。
#
# Crontab 挂载示例（每 5 分钟巡检一次）：
#   */5 * * * * cd /opt/fengfan && /bin/bash scripts/prod-healthcheck.sh >> /var/log/fengfan-healthcheck.log 2>&1
# =============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

# 安全逐行解析 .env（禁止裸 source .env 执行任意命令或被未转义特殊字符截断）
load_env_safely() {
  local env_file="$1"
  local line key val
  while IFS= read -r line || [[ -n "${line}" ]]; do
    line="${line%$'\r'}"
    [[ -z "${line}" || "${line}" =~ ^[[:space:]]*# ]] && continue
    if [[ "${line}" =~ ^[[:space:]]*(export[[:space:]]+)?([A-Za-z_][A-Za-z0-9_]*)=(.*)$ ]]; then
      key="${BASH_REMATCH[2]}"
      val="${BASH_REMATCH[3]}"
      if [[ -z "${!key+x}" ]]; then
        if [[ "${val}" =~ ^\"(.*)\"$ ]]; then
          val="${BASH_REMATCH[1]}"
        elif [[ "${val}" =~ ^\'(.*)\'$ ]]; then
          val="${BASH_REMATCH[1]}"
        else
          if [[ "${val}" =~ ^([^#]*[^[:space:]])[[:space:]]+#.*$ ]]; then
            val="${BASH_REMATCH[1]}"
          elif [[ "${val}" =~ ^[[:space:]]*#.*$ ]]; then
            val=""
          fi
          val="${val#"${val%%[![:space:]]*}"}"
          val="${val%"${val##*[![:space:]]}"}"
        fi
        export "${key}=${val}"
      fi
    fi
  done < "${env_file}"
}

if [[ -f "${REPO_ROOT}/.env" ]]; then
  load_env_safely "${REPO_ROOT}/.env"
fi

HEALTH_URL="${HEALTH_URL:-http://127.0.0.1:${APP_PORT:-8080}/health/ready}"
HEALTH_TIMEOUT_SEC="${HEALTH_TIMEOUT_SEC:-8}"
DISK_MOUNT="${DISK_MOUNT:-/}"
DISK_THRESHOLD="${DISK_THRESHOLD:-85}"
DINGTALK_WEBHOOK_URL="${DINGTALK_WEBHOOK_URL:-}"
HOST_LABEL="$(hostname 2>/dev/null || echo 'fengfan-host')"

build_dingtalk_markdown_json() {
  local title="$1"
  local body="$2"
  local py_bin=""
  if command -v python3 >/dev/null 2>&1 && python3 -c "import sys" >/dev/null 2>&1; then
    py_bin="python3"
  elif command -v python >/dev/null 2>&1 && python -c "import sys" >/dev/null 2>&1; then
    py_bin="python"
  fi
  if [[ -n "${py_bin}" ]]; then
    printf '%s\0%s' "${title}" "${body}" | "${py_bin}" -c \
      'import json, sys; raw = sys.stdin.buffer.read().decode("utf-8", errors="replace"); t, b = (raw.split("\0", 1) + [""])[:2]; sys.stdout.buffer.write(json.dumps({"msgtype": "markdown", "markdown": {"title": t, "text": b}}, ensure_ascii=False).encode("utf-8"))'
    return
  fi
  json_esc() {
    local s="$1"
    s="${s//\\/\\\\}"
    s="${s//\"/\\\"}"
    s="${s//$'\r'/}"
    s="${s//$'\t'/\\t}"
    s="${s//$'\n'/\\n}"
    printf '%s' "${s}"
  }
  printf '{"msgtype":"markdown","markdown":{"title":"%s","text":"%s"}}\n' "$(json_esc "${title}")" "$(json_esc "${body}")"
}

send_dingtalk_alert() {
  local title="$1"
  local detail="$2"
  if [[ -z "${DINGTALK_WEBHOOK_URL}" ]]; then
    return 0
  fi
  local full_text
  printf -v full_text '### %s\n- **主机**: %s\n- **时间**: %s\n%s' \
    "${title}" "${HOST_LABEL}" "$(date '+%Y-%m-%d %H:%M:%S')" "${detail}"
  build_dingtalk_markdown_json "${title}" "${full_text}" | \
    curl -fsSL -X POST "${DINGTALK_WEBHOOK_URL}" \
      -H 'Content-Type: application/json; charset=utf-8' \
      --data-binary @- \
      >/dev/null 2>&1 || true
}

FAILURES=0
ALERT_DETAILS=""

# ── 1. 巡检 /health/ready 深度就绪端点（禁跟随重定向，防 SSRF/误判） ───────────────
HTTP_RAW="$(curl -sS --max-time "${HEALTH_TIMEOUT_SEC}" -w $'\n%{http_code}' "${HEALTH_URL}" 2>/dev/null || true)"
HTTP_CODE="${HTTP_RAW##*$'\n'}"
HTTP_BODY="${HTTP_RAW%$'\n'*}"
if [[ "${HTTP_RAW}" != *$'\n'* ]]; then
  HTTP_CODE="000"
  HTTP_BODY=""
fi

if [[ "${HTTP_CODE}" != "200" ]] || ! printf '%s' "${HTTP_BODY}" | grep -q '"status"[[:space:]]*:[[:space:]]*"ok"'; then
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] ALERT: Readiness endpoint check failed (${HEALTH_URL}), http_code=${HTTP_CODE}, response='${HTTP_BODY}'" >&2
  FAILURES=$((FAILURES + 1))
  ALERT_DETAILS+="- **服务深度就绪探活失败**: \`${HEALTH_URL}\` 返回 HTTP ${HTTP_CODE}（响应: \`${HTTP_BODY:-empty}\`）"$'\n'
else
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] OK: Readiness endpoint ${HEALTH_URL} is healthy (HTTP ${HTTP_CODE})."
fi

# ── 2. 巡检宿主机磁盘水位 ───────────────────────────────────────────────────
DISK_USAGE="$(df -P "${DISK_MOUNT}" 2>/dev/null | awk 'NR==2 {gsub(/%/,"",$5); print $5}' || true)"
if [[ -z "${DISK_USAGE}" || ! "${DISK_USAGE}" =~ ^[0-9]+$ ]]; then
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] ALERT: Failed to read disk usage for '${DISK_MOUNT}'" >&2
  FAILURES=$((FAILURES + 1))
  ALERT_DETAILS+="- **磁盘巡检失败**: 无法读取挂载点 \`${DISK_MOUNT}\` 使用率"$'\n'
elif (( DISK_USAGE > DISK_THRESHOLD )); then
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] ALERT: Disk usage on '${DISK_MOUNT}' is ${DISK_USAGE}% (threshold: ${DISK_THRESHOLD}%)" >&2
  FAILURES=$((FAILURES + 1))
  ALERT_DETAILS+="- **磁盘水位过高**: 挂载点 \`${DISK_MOUNT}\` 已用 **${DISK_USAGE}%**（告警阈值 ${DISK_THRESHOLD}%）"$'\n'
else
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] OK: Disk usage on '${DISK_MOUNT}' is ${DISK_USAGE}% (<= ${DISK_THRESHOLD}%)."
fi

if (( FAILURES > 0 )); then
  send_dingtalk_alert "【风帆告警】生产巡检发现 ${FAILURES} 项异常" "${ALERT_DETAILS}"
  exit 1
fi

exit 0
