#!/usr/bin/env bash
# =============================================================================
# scripts/prod-backup.sh — 风帆企业智能助手平台 · 生产数据库每日自动备份脚本（任务137/#14/A17）
# =============================================================================
# 功能：
#   1. 自动加载项目 .env（若存在），兼容自建容器 PostgreSQL（docker exec）与云托管 RDS（直连 pg_dump）；
#   2. 执行 pg_dump 自定义压缩格式（-Fc -Z 6）备份，自动遵循 DB_SSLMODE（如 require/verify-full）；
#   3. 校验备份文件存在且非空（> 0 字节），失败立即清理残缺文件并发送钉钉告警；
#   4. 自动清理超过 RETENTION_DAYS（默认 14 天）的历史备份；
#   5. 可选通过 DINGTALK_WEBHOOK_URL 推送备份结果通知。
#
# Crontab 挂载示例（每日凌晨 02:30 执行）：
#   30 2 * * * cd /opt/fengfan && /bin/bash scripts/prod-backup.sh >> /var/log/fengfan-backup.log 2>&1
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
      # 仅在当前环境未显式覆盖该变量时回填
      if [[ -z "${!key+x}" ]]; then
        if [[ "${val}" =~ ^\"(.*)\"$ ]]; then
          val="${BASH_REMATCH[1]}"
        elif [[ "${val}" =~ ^\'(.*)\'$ ]]; then
          val="${BASH_REMATCH[1]}"
        else
          # 剥离行内空白引导注释（如 DB_HOST=postgres   # comment）并去除首尾空白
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

BACKUP_DIR="${BACKUP_DIR:-/var/backups/fengfan/postgres}"
FILES_BACKUP_DIR="${FILES_BACKUP_DIR:-/var/backups/fengfan/files}"
FILES_SOURCE_DIR="${FILES_SOURCE_DIR:-}"
FILES_DOCKER_VOLUME="${FILES_DOCKER_VOLUME:-}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"
PG_CONTAINER="${PG_CONTAINER:-fengfan-postgres}"
DB_HOST="${DB_HOST:-postgres}"
DB_PORT="${DB_PORT:-5432}"
DB_USER="${DB_USER:-postgres}"
DB_NAME="${DB_NAME:-WeKnora}"
DB_SSLMODE="${DB_SSLMODE:-disable}"
DINGTALK_WEBHOOK_URL="${DINGTALK_WEBHOOK_URL:-}"
NOTIFY_ON_SUCCESS="${NOTIFY_ON_SUCCESS:-false}"

TIMESTAMP="$(date '+%Y%m%d_%H%M%S')"
HOST_LABEL="$(hostname 2>/dev/null || echo 'fengfan-host')"
BACKUP_FILE="${BACKUP_DIR}/fengfan_${DB_NAME}_${TIMESTAMP}.dump"

send_dingtalk_msg() {
  local title="$1"
  local text="$2"
  if [[ -z "${DINGTALK_WEBHOOK_URL}" ]]; then
    return 0
  fi
  curl -fsSL -X POST "${DINGTALK_WEBHOOK_URL}" \
    -H 'Content-Type: application/json' \
    -d "{\"msgtype\":\"markdown\",\"markdown\":{\"title\":\"${title}\",\"text\":\"### ${title}\n- **主机**: ${HOST_LABEL}\n- **时间**: $(date '+%Y-%m-%d %H:%M:%S')\n${text}\"}}" \
    >/dev/null 2>&1 || true
}

mkdir -p "${BACKUP_DIR}"
echo "[$(date '+%Y-%m-%d %H:%M:%S')] Starting PostgreSQL backup for database '${DB_NAME}' -> ${BACKUP_FILE}"

run_backup() {
  # 若本地存在运行中的 fengfan-postgres 容器且 DB_HOST 为容器默认名（postgres/127.0.0.1/localhost），优先走容器内 pg_dump
  if command -v docker >/dev/null 2>&1 && \
     [[ "${DB_HOST}" == "postgres" || "${DB_HOST}" == "127.0.0.1" || "${DB_HOST}" == "localhost" ]] && \
     docker ps --format '{{.Names}}' 2>/dev/null | grep -qx "${PG_CONTAINER}"; then
    docker exec -e PGPASSWORD="${DB_PASSWORD:-}" "${PG_CONTAINER}" \
      pg_dump -U "${DB_USER}" -d "${DB_NAME}" -Fc -Z 6 > "${BACKUP_FILE}"
  else
    # 云托管 RDS 或远程 PostgreSQL：使用宿主机 pg_dump 并透传 PGSSLMODE
    PGPASSWORD="${DB_PASSWORD:-}" PGSSLMODE="${DB_SSLMODE}" \
      pg_dump -h "${DB_HOST}" -p "${DB_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -Fc -Z 6 -f "${BACKUP_FILE}"
  fi
}

if ! run_backup; then
  rm -f "${BACKUP_FILE}"
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: pg_dump execution failed!" >&2
  send_dingtalk_msg "【风帆告警】数据库备份失败" "- **数据库**: ${DB_NAME} (${DB_HOST}:${DB_PORT})\n- **原因**: pg_dump 执行返回非零状态码"
  exit 1
fi

# 校验备份文件存在且字节数 > 0
if [[ ! -s "${BACKUP_FILE}" ]]; then
  rm -f "${BACKUP_FILE}"
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: backup file is empty!" >&2
  send_dingtalk_msg "【风帆告警】数据库备份文件为空" "- **数据库**: ${DB_NAME}\n- **文件**: ${BACKUP_FILE}"
  exit 1
fi

FILE_SIZE="$(du -h "${BACKUP_FILE}" | awk '{print $1}')"
echo "[$(date '+%Y-%m-%d %H:%M:%S')] Backup succeeded: ${BACKUP_FILE} (${FILE_SIZE})"

# 可选备份本地上传文件目录或命名 Docker 卷（防止仅恢复数据库后知识库原文件丢失）
FILES_ARCHIVE_NOTE=""
if [[ -n "${FILES_SOURCE_DIR}" && -d "${FILES_SOURCE_DIR}" ]]; then
  mkdir -p "${FILES_BACKUP_DIR}"
  FILES_TAR="${FILES_BACKUP_DIR}/fengfan_files_${TIMESTAMP}.tar.gz"
  if tar -czf "${FILES_TAR}" -C "${FILES_SOURCE_DIR}" .; then
    FILES_ARCHIVE_NOTE=" + files($(du -h "${FILES_TAR}" | awk '{print $1}'))"
    find "${FILES_BACKUP_DIR}" -maxdepth 1 -type f -name "fengfan_files_*.tar.gz" -mtime +"${RETENTION_DAYS}" -delete || true
  else
    rm -f "${FILES_TAR}"
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: file directory archive failed (${FILES_SOURCE_DIR})!" >&2
    send_dingtalk_msg "【风帆告警】附件目录备份失败" "- **目录**: ${FILES_SOURCE_DIR}\n- **数据库备份**: 已成功 (${FILE_SIZE})"
    exit 1
  fi
elif [[ -n "${FILES_DOCKER_VOLUME}" ]] && command -v docker >/dev/null 2>&1 && docker volume inspect "${FILES_DOCKER_VOLUME}" >/dev/null 2>&1; then
  mkdir -p "${FILES_BACKUP_DIR}"
  FILES_TAR="${FILES_BACKUP_DIR}/fengfan_vol_${FILES_DOCKER_VOLUME}_${TIMESTAMP}.tar.gz"
  if docker run --rm -v "${FILES_DOCKER_VOLUME}:/src:ro" -v "${FILES_BACKUP_DIR}:/dst" busybox:1.36 \
    tar -czf "/dst/$(basename "${FILES_TAR}")" -C /src .; then
    FILES_ARCHIVE_NOTE=" + volume:${FILES_DOCKER_VOLUME}($(du -h "${FILES_TAR}" | awk '{print $1}'))"
    find "${FILES_BACKUP_DIR}" -maxdepth 1 -type f -name "fengfan_vol_*.tar.gz" -mtime +"${RETENTION_DAYS}" -delete || true
  else
    rm -f "${FILES_TAR}"
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: Docker volume archive failed (${FILES_DOCKER_VOLUME})!" >&2
    send_dingtalk_msg "【风帆告警】Docker 文件卷备份失败" "- **卷名**: ${FILES_DOCKER_VOLUME}\n- **数据库备份**: 已成功 (${FILE_SIZE})"
    exit 1
  fi
fi

# 清理超过 RETENTION_DAYS 的旧备份
DELETED_COUNT="$(find "${BACKUP_DIR}" -maxdepth 1 -type f -name "fengfan_${DB_NAME}_*.dump" -mtime +"${RETENTION_DAYS}" -print -delete | wc -l | tr -d ' ')"
echo "[$(date '+%Y-%m-%d %H:%M:%S')] Retention cleanup (> ${RETENTION_DAYS} days): removed ${DELETED_COUNT} old dump(s).${FILES_ARCHIVE_NOTE}"

if [[ "${NOTIFY_ON_SUCCESS}" == "true" ]]; then
  send_dingtalk_msg "【风帆运维】数据库每日备份完成" "- **文件**: \`${BACKUP_FILE}\`\n- **大小**: ${FILE_SIZE}${FILES_ARCHIVE_NOTE}\n- **清理过期备份**: ${DELETED_COUNT} 份（保留 ${RETENTION_DAYS} 天）"
fi
