#!/usr/bin/env bash
# =============================================================================
# scripts/prod-restore.sh — 风帆企业智能助手平台 · 生产灾备恢复与演练核验脚本（任务216/226 / A122/A132）
# =============================================================================
# 功能：
#   1. 与 scripts/prod-backup.sh 严格配对，安全解析 .env（零 source 注入风险）；
#   2. 支持 --check-only 只读演练校验（核验 pg_dump 自定义格式目录清单与 tar.gz 完整性，不改动目标库）；
#   3. 真实恢复强制要求 --confirm-restore 显式确认，防止运维误敲覆盖生产库；
#   4. 兼容本地容器 fengfan-postgres（docker exec -i pg_restore）与云托管 RDS（直连 pg_restore）；
#   5. 支持将 --files-tar 恢复至宿主机目录（--files-dest）或 Docker 命名卷（--files-volume / 自动探测 data-files 卷）；
#   6. 恢复完成后自动查询 schema_migrations 版本、tenants 与 users 行数输出验收摘要，异常时安全 JSON 转义推送钉钉告警。
#
# 用法示例：
#   # 仅校验备份归档完整性（推荐纳入每周自动灾备巡检）：
#   bash scripts/prod-restore.sh --dump /var/backups/fengfan/postgres/fengfan_WeKnora_20261207.dump --check-only
#
#   # 在隔离演练环境执行全量恢复（数据库 + Docker 命名卷或本地上传文件目录）：
#   bash scripts/prod-restore.sh \
#     --dump /var/backups/fengfan/postgres/fengfan_WeKnora_20261207.dump \
#     --files-tar /var/backups/fengfan/files/fengfan_vol_weknora_data-files_20261207.tar.gz \
#     --files-volume weknora_data-files \
#     --confirm-restore
# =============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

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

DUMP_FILE=""
FILES_TAR=""
FILES_DEST=""
FILES_VOLUME=""
CHECK_ONLY="false"
CONFIRM_RESTORE="false"
ALLOW_RUNNING_APP="false"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --dump)
      [[ $# -ge 2 && -n "${2:-}" ]] || { echo "ERROR: --dump requires a path argument" >&2; exit 2; }
      DUMP_FILE="$2"
      shift 2
      ;;
    --files-tar)
      [[ $# -ge 2 && -n "${2:-}" ]] || { echo "ERROR: --files-tar requires a path argument" >&2; exit 2; }
      FILES_TAR="$2"
      shift 2
      ;;
    --files-dest)
      [[ $# -ge 2 && -n "${2:-}" ]] || { echo "ERROR: --files-dest requires a directory argument" >&2; exit 2; }
      FILES_DEST="$2"
      shift 2
      ;;
    --files-volume)
      [[ $# -ge 2 && -n "${2:-}" ]] || { echo "ERROR: --files-volume requires a Docker volume name" >&2; exit 2; }
      FILES_VOLUME="$2"
      shift 2
      ;;
    --check-only)
      CHECK_ONLY="true"
      shift
      ;;
    --confirm-restore)
      CONFIRM_RESTORE="true"
      shift
      ;;
    --allow-running-app)
      ALLOW_RUNNING_APP="true"
      shift
      ;;
    -h|--help)
      sed -n '2,24p' "${BASH_SOURCE[0]}"
      exit 0
      ;;
    *)
      echo "ERROR: unknown argument '$1' (use --help for usage)" >&2
      exit 2
      ;;
  esac
done

if [[ -z "${DUMP_FILE}" ]]; then
  echo "ERROR: --dump <path-to-fengfan.dump> is required" >&2
  exit 2
fi

if [[ ! -s "${DUMP_FILE}" ]]; then
  echo "ERROR: dump file does not exist or is empty: ${DUMP_FILE}" >&2
  exit 1
fi

if [[ -n "${FILES_TAR}" && ! -s "${FILES_TAR}" ]]; then
  echo "ERROR: files archive does not exist or is empty: ${FILES_TAR}" >&2
  exit 1
fi

if [[ -f "${REPO_ROOT}/.env" ]]; then
  load_env_safely "${REPO_ROOT}/.env"
fi

PG_CONTAINER="${PG_CONTAINER:-fengfan-postgres}"
APP_CONTAINER="${APP_CONTAINER:-fengfan-app}"
BUSYBOX_IMAGE="${BUSYBOX_IMAGE:-busybox:1.36}"
DB_HOST="${DB_HOST:-postgres}"
DB_PORT="${DB_PORT:-5432}"
DB_USER="${DB_USER:-postgres}"
DB_NAME="${DB_NAME:-WeKnora}"
DB_SSLMODE="${DB_SSLMODE:-disable}"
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

send_dingtalk_msg() {
  local title="$1"
  local text="$2"
  if [[ -z "${DINGTALK_WEBHOOK_URL}" ]]; then
    return 0
  fi
  local full_text
  printf -v full_text '### %s\n- **主机**: %s\n- **时间**: %s\n%s' \
    "${title}" "${HOST_LABEL}" "$(date '+%Y-%m-%d %H:%M:%S')" "${text}"
  build_dingtalk_markdown_json "${title}" "${full_text}" | \
    curl -fsSL -X POST "${DINGTALK_WEBHOOK_URL}" \
      -H 'Content-Type: application/json; charset=utf-8' \
      --data-binary @- \
      >/dev/null 2>&1 || true
}

use_local_pg_container() {
  command -v docker >/dev/null 2>&1 && \
    [[ "${DB_HOST}" == "postgres" || "${DB_HOST}" == "127.0.0.1" || "${DB_HOST}" == "localhost" ]] && \
    docker ps --format '{{.Names}}' 2>/dev/null | grep -qx "${PG_CONTAINER}"
}

resolve_restore_docker_volume() {
  if [[ -n "${FILES_VOLUME}" ]]; then
    printf '%s\n' "${FILES_VOLUME}"
    return 0
  fi
  if [[ -n "${FILES_DOCKER_VOLUME:-}" ]]; then
    printf '%s\n' "${FILES_DOCKER_VOLUME%%[, ]*}"
    return 0
  fi
  # Infer volume name from fengfan_vol_<volume>_YYYYMMDD_HHMMSS.tar.gz filename if applicable
  local base
  base="$(basename "${FILES_TAR}")"
  if [[ "${base}" =~ ^fengfan_vol_(.+)_[0-9]{8}(_[0-9]{6})?\.tar\.gz$ ]]; then
    printf '%s\n' "${BASH_REMATCH[1]}"
    return 0
  fi
  if command -v docker >/dev/null 2>&1; then
    local mounted
    mounted="$(docker inspect --format '{{range .Mounts}}{{if and (eq .Type "volume") (eq .Destination "/data/files")}}{{.Name}}{{end}}{{end}}' "${APP_CONTAINER}" 2>/dev/null || true)"
    if [[ -n "${mounted}" ]]; then
      printf '%s\n' "${mounted}"
      return 0
    fi
    mounted="$(docker volume ls --format '{{.Name}}' 2>/dev/null | grep -E '(^|[-_])data-files$' | grep -v '_dev$' | head -n 1 || true)"
    if [[ -n "${mounted}" ]]; then
      printf '%s\n' "${mounted}"
      return 0
    fi
  fi
  return 0
}

verify_dump_header() {
  # PostgreSQL custom dump (-Fc) starts with 5-byte magic "PGDMP"
  local magic
  magic="$(head -c 5 "${DUMP_FILE}" 2>/dev/null || true)"
  if [[ "${magic}" != "PGDMP" ]]; then
    echo "ERROR: ${DUMP_FILE} does not have PostgreSQL custom-format magic header 'PGDMP'!" >&2
    return 1
  fi
  if command -v pg_restore >/dev/null 2>&1; then
    local toc_out toc_lines
    toc_out="$(pg_restore --list "${DUMP_FILE}")"
    toc_lines="$(printf '%s\n' "${toc_out}" | grep -cv '^;' || true)"
    if [[ "${toc_lines}" -le 0 ]]; then
      echo "ERROR: pg_restore --list returned 0 catalog items for ${DUMP_FILE}" >&2
      return 1
    fi
    echo "[OK] pg_restore TOC verified (${toc_lines} catalog items): ${DUMP_FILE}"
  elif use_local_pg_container; then
    local toc_out toc_lines
    toc_out="$(docker exec -i "${PG_CONTAINER}" pg_restore --list < "${DUMP_FILE}")"
    toc_lines="$(printf '%s\n' "${toc_out}" | grep -cv '^;' || true)"
    if [[ "${toc_lines}" -le 0 ]]; then
      echo "ERROR: container pg_restore --list returned 0 catalog items for ${DUMP_FILE}" >&2
      return 1
    fi
    echo "[OK] container pg_restore TOC verified (${toc_lines} catalog items): ${DUMP_FILE}"
  else
    echo "[OK] PGDMP magic header & non-zero size verified: ${DUMP_FILE}"
  fi
}

verify_files_tar() {
  if [[ -z "${FILES_TAR}" ]]; then
    return 0
  fi
  local count
  count="$(tar -tzf "${FILES_TAR}" | wc -l | tr -d ' ')"
  echo "[OK] files archive verified (${count} entries): ${FILES_TAR}"
}

echo "[$(date '+%Y-%m-%d %H:%M:%S')] Verifying backup artifact integrity..."
verify_dump_header
verify_files_tar

if [[ "${CHECK_ONLY}" == "true" ]]; then
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] --check-only completed successfully (no data modified)."
  exit 0
fi

if [[ "${CONFIRM_RESTORE}" != "true" ]]; then
  echo "ERROR: destructive restore aborted — pass --confirm-restore to execute restore into database '${DB_NAME}'." >&2
  exit 2
fi

# PROD-P0-14: Refuse destructive pg_restore --clean while fengfan-app is still running and holding DB locks
# unless the operator explicitly acknowledges via --allow-running-app.
APP_CONTAINER="${APP_CONTAINER:-${FENGFAN_APP_CONTAINER:-fengfan-app}}"
if [[ "${ALLOW_RUNNING_APP}" != "true" ]] && command -v docker >/dev/null 2>&1; then
  if [[ "$(docker inspect -f '{{.State.Running}}' "${APP_CONTAINER}" 2>/dev/null || true)" == "true" ]]; then
    echo "ERROR: container '${APP_CONTAINER}' is still running and may hold PostgreSQL locks during --clean restore." >&2
    echo "       Stop it first (docker compose stop app) or pass --allow-running-app to override." >&2
    exit 2
  fi
fi

RESOLVED_DEST=""
if [[ -n "${FILES_TAR}" ]]; then
  if [[ -n "${FILES_DEST}" ]]; then
    mkdir -p "${FILES_DEST}"
    RESOLVED_DEST="$(cd "${FILES_DEST}" && pwd -P)"
    case "${RESOLVED_DEST}" in
      ""|"/"|"/bin"|"/boot"|"/dev"|"/etc"|"/home"|"/lib"|"/lib64"|"/opt"|"/proc"|"/root"|"/run"|"/sbin"|"/sys"|"/tmp"|"/usr"|"/var")
        echo "ERROR: refusing to clear unsafe --files-dest path '${FILES_DEST}' (resolved: '${RESOLVED_DEST}')" >&2
        exit 2
        ;;
    esac
  else
    RESOLVED_RESTORE_VOL="$(resolve_restore_docker_volume)"
    if [[ -z "${RESOLVED_RESTORE_VOL}" ]]; then
      echo "ERROR: --files-dest <target-dir> or --files-volume <docker-volume> is required when restoring --files-tar" >&2
      exit 2
    fi
  fi
fi

TOC_FILE="$(mktemp)"
cleanup_restore_tmp() {
  rm -f "${TOC_FILE:-}"
  if use_local_pg_container; then
    docker exec "${PG_CONTAINER}" rm -f /tmp/fengfan_restore.toc >/dev/null 2>&1 || true
  fi
}
trap cleanup_restore_tmp EXIT

echo "[$(date '+%Y-%m-%d %H:%M:%S')] Restoring PostgreSQL dump into database '${DB_NAME}'..."
SUMMARY=""
RESTORE_FAILED=0
# Avoid `if ! { ... }` which silently disables `set -e` inside the compound block in Bash.
# Export PGPASSWORD so `docker exec -e PGPASSWORD` inherits it without exposing plaintext in `ps`.
export PGPASSWORD="${DB_PASSWORD:-}"
if use_local_pg_container; then
  if ! (docker exec -i "${PG_CONTAINER}" pg_restore -l < "${DUMP_FILE}" | grep -v 'COMMENT - EXTENSION' > "${TOC_FILE}"); then
    RESTORE_FAILED=1
  elif ! docker exec -i "${PG_CONTAINER}" sh -c 'cat > /tmp/fengfan_restore.toc' < "${TOC_FILE}"; then
    RESTORE_FAILED=1
  elif ! docker exec -i -e PGPASSWORD "${PG_CONTAINER}" \
    pg_restore -U "${DB_USER}" -d "${DB_NAME}" --clean --if-exists --no-owner --no-privileges --exit-on-error -L /tmp/fengfan_restore.toc < "${DUMP_FILE}"; then
    RESTORE_FAILED=1
  elif ! SUMMARY="$(docker exec -e PGPASSWORD "${PG_CONTAINER}" \
    psql -U "${DB_USER}" -d "${DB_NAME}" -Atc \
    "SELECT (SELECT COALESCE(MAX(version),0) FROM schema_migrations) || '|' || (SELECT COALESCE(COUNT(*),0) FROM tenants) || '|' || (SELECT COALESCE(COUNT(*),0) FROM users);")"; then
    RESTORE_FAILED=1
  fi
else
  if ! (pg_restore -l "${DUMP_FILE}" | grep -v 'COMMENT - EXTENSION' > "${TOC_FILE}"); then
    RESTORE_FAILED=1
  elif ! PGSSLMODE="${DB_SSLMODE}" \
    pg_restore -h "${DB_HOST}" -p "${DB_PORT}" -U "${DB_USER}" -d "${DB_NAME}" \
    --clean --if-exists --no-owner --no-privileges --exit-on-error -L "${TOC_FILE}" "${DUMP_FILE}"; then
    RESTORE_FAILED=1
  elif ! SUMMARY="$(PGSSLMODE="${DB_SSLMODE}" \
    psql -h "${DB_HOST}" -p "${DB_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -Atc \
    "SELECT (SELECT COALESCE(MAX(version),0) FROM schema_migrations) || '|' || (SELECT COALESCE(COUNT(*),0) FROM tenants) || '|' || (SELECT COALESCE(COUNT(*),0) FROM users);")"; then
    RESTORE_FAILED=1
  fi
fi
unset PGPASSWORD

if [[ "${RESTORE_FAILED}" != "0" ]]; then
  send_dingtalk_msg "【风帆告警】数据库灾备恢复失败" "- **数据库**: ${DB_NAME}"$'\n'"- **归档**: \`${DUMP_FILE}\`"
  exit 1
fi

if [[ -n "${FILES_TAR}" ]]; then
  if ! gzip -t "${FILES_TAR}" 2>/dev/null; then
    echo "ERROR: files archive failed integrity check (gzip -t): ${FILES_TAR}" >&2
    exit 1
  fi
  if [[ -n "${FILES_DEST}" ]]; then
    STAGE_DIR="$(mktemp -d "${RESOLVED_DEST}.stage.XXXXXX")"
    if ! tar --no-same-owner --no-same-permissions -xzf "${FILES_TAR}" -C "${STAGE_DIR}"; then
      rm -rf "${STAGE_DIR}"
      echo "ERROR: failed to extract ${FILES_TAR} into staging dir; existing files preserved" >&2
      exit 1
    fi
    find "${RESOLVED_DEST}" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +
    cp -a "${STAGE_DIR}/." "${RESOLVED_DEST}/"
    rm -rf "${STAGE_DIR}"
    if [[ "$(id -u)" == "0" ]]; then
      chown -R 1000:1000 "${RESOLVED_DEST}" 2>/dev/null || true
    fi
    echo "[OK] Restored file attachments into directory ${RESOLVED_DEST} (staged & verified)"
  else
    if ! command -v docker >/dev/null 2>&1; then
      echo "ERROR: docker CLI not found to restore volume '${RESOLVED_RESTORE_VOL}'" >&2
      exit 1
    fi
    docker volume inspect "${RESOLVED_RESTORE_VOL}" >/dev/null 2>&1 || docker volume create "${RESOLVED_RESTORE_VOL}" >/dev/null
    docker run --rm -i -v "${RESOLVED_RESTORE_VOL}:/dst" "${BUSYBOX_IMAGE}" \
      sh -ec 'find /dst -mindepth 1 -maxdepth 1 -exec rm -rf -- {} + && tar --no-same-owner --no-same-permissions -xzf - -C /dst && chown -R 1000:1000 /dst' < "${FILES_TAR}"
    echo "[OK] Restored file attachments into Docker volume ${RESOLVED_RESTORE_VOL} (owner 1000:1000)"
  fi
fi

IFS='|' read -r MIG_VER TENANT_CNT USER_CNT <<< "${SUMMARY}"
echo "[$(date '+%Y-%m-%d %H:%M:%S')] Restore completed & verified: schema_migrations=${MIG_VER}, tenants=${TENANT_CNT}, users=${USER_CNT}"
