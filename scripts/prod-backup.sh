#!/usr/bin/env bash
# =============================================================================
# scripts/prod-backup.sh — 风帆企业智能助手平台 · 生产数据库与文件卷每日自动备份脚本（任务137/226/#14/A17/A132）
# =============================================================================
# 功能：
#   1. 自动安全加载项目 .env（若存在），兼容自建容器 PostgreSQL（docker exec）与云托管 RDS（直连 pg_dump）；
#   2. 执行 pg_dump 自定义压缩格式（-Fc -Z 6）备份，自动遵循 DB_SSLMODE（如 require/verify-full）；
#   3. 校验备份文件存在且非空（> 0 字节），失败立即清理残缺文件并发送钉钉告警；
#   4. 默认自动探测并备份本地附件/对象存储 Docker 命名卷（data-files / minio_data）或宿主机目录；
#   5. 自动清理超过 RETENTION_DAYS（默认 14 天）的历史备份；
#   6. 通过安全 JSON 编码向 DINGTALK_WEBHOOK_URL 推送备份结果或告警通知（防引号/换行截断 JSON）。
#
# Crontab 挂载示例（每日凌晨 02:30 执行）：
#   30 2 * * * cd /opt/fengfan && /bin/bash scripts/prod-backup.sh >> /var/log/fengfan-backup.log 2>&1
# =============================================================================

set -euo pipefail
# Restrictive umask so PostgreSQL dumps and file archives are never world-readable (0600/0700)
umask 077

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
SKIP_FILES_BACKUP="${SKIP_FILES_BACKUP:-false}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"
PG_CONTAINER="${PG_CONTAINER:-fengfan-postgres}"
APP_CONTAINER="${APP_CONTAINER:-fengfan-app}"
MINIO_CONTAINER="${MINIO_CONTAINER:-fengfan-minio}"
BUSYBOX_IMAGE="${BUSYBOX_IMAGE:-busybox:1.36}"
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

discover_default_docker_volumes() {
  command -v docker >/dev/null 2>&1 || return 0
  local found=() vol

  append_unique_vol() {
    local candidate="$1" existing
    [[ -z "${candidate}" ]] && return 0
    for existing in "${found[@]+"${found[@]}"}"; do
      [[ "${existing}" == "${candidate}" ]] && return 0
    done
    found+=("${candidate}")
  }

  # 1. Inspect live container mounts (/data/files on fengfan-app, /data on fengfan-minio)
  vol="$(docker inspect --format '{{range .Mounts}}{{if and (eq .Type "volume") (eq .Destination "/data/files")}}{{.Name}}{{end}}{{end}}' "${APP_CONTAINER}" 2>/dev/null || true)"
  append_unique_vol "${vol}"
  vol="$(docker inspect --format '{{range .Mounts}}{{if and (eq .Type "volume") (eq .Destination "/data")}}{{.Name}}{{end}}{{end}}' "${MINIO_CONTAINER}" 2>/dev/null || true)"
  append_unique_vol "${vol}"

  # 2. Scan named volumes for compose-created `data-files` and `minio_data` (excluding langfuse_minio_data and *_dev)
  while IFS= read -r vol; do
    [[ -z "${vol}" ]] && continue
    [[ "${vol}" == *"langfuse_minio_data"* || "${vol}" == *"_dev" ]] && continue
    if [[ "${vol}" == "data-files" || "${vol}" == *"_data-files" || "${vol}" == *"-data-files" || \
          "${vol}" == "minio_data" || "${vol}" == *"_minio_data" || "${vol}" == *"-minio_data" ]]; then
      append_unique_vol "${vol}"
    fi
  done < <(docker volume ls --format '{{.Name}}' 2>/dev/null || true)

  if (( ${#found[@]} > 0 )); then
    printf '%s\n' "${found[@]}"
  fi
}

mkdir -p "${BACKUP_DIR}"
chmod 700 "${BACKUP_DIR}" 2>/dev/null || true
echo "[$(date '+%Y-%m-%d %H:%M:%S')] Starting PostgreSQL backup for database '${DB_NAME}' -> ${BACKUP_FILE}"

BACKUP_TMP="${BACKUP_FILE}.tmp.$$"
run_backup() {
  export PGPASSWORD="${DB_PASSWORD:-}"
  local rc=0
  # 若本地存在运行中的 fengfan-postgres 容器且 DB_HOST 为容器默认名（postgres/127.0.0.1/localhost），优先走容器内 pg_dump
  #
  # --enable-row-security（M-4）：000197 对 10 张表开启了 FORCE ROW LEVEL SECURITY。
  # pg_dump 默认 row_security=off，只要连库角色不是超级用户也没有 BYPASSRLS，导出
  # 受 RLS 约束的表就直接报 "query would be affected by row-level security policy"，
  # 于是托管 PostgreSQL（通常就是非超级用户）上线后每晚备份全部失败。
  #
  # 该开关让 pg_dump 在导出时启用行安全。000197 的策略默认放行——只有事务显式
  # SET LOCAL app.rls_enforced='on' 才真正过滤——所以备份导出的仍是完整数据，
  # 不会丢行。
  #
  # 注意：这个开关是必要条件，不是充分条件。实测（ParadeDB 镜像 + 非超级用户）加
  # 上它之后，RLS 报错消失，但会把下一个权限问题暴露出来：
  #   permission denied for schema tiger
  # 因为 pg_dump 会遍历库里所有 schema（tiger / topology / paradedb / pdb 由扩展
  # 创建），而备份角色没有它们的 USAGE。托管库上线前必须由 DBA 预授：
  #   GRANT USAGE ON SCHEMA paradedb, pdb, topology, tiger TO <backup_role>;
  # 或改用带 BYPASSRLS 的专用备份角色。授予后实测导出成功。
  if command -v docker >/dev/null 2>&1 && \
     [[ "${DB_HOST}" == "postgres" || "${DB_HOST}" == "127.0.0.1" || "${DB_HOST}" == "localhost" ]] && \
     docker ps --format '{{.Names}}' 2>/dev/null | grep -qx "${PG_CONTAINER}"; then
    docker exec -e PGPASSWORD "${PG_CONTAINER}" \
      pg_dump --enable-row-security -U "${DB_USER}" -d "${DB_NAME}" -Fc -Z 6 > "${BACKUP_TMP}" || rc=$?
    if (( rc == 0 )); then
      docker exec -i "${PG_CONTAINER}" pg_restore -l < "${BACKUP_TMP}" >/dev/null 2>&1 || rc=$?
    fi
  else
    # 云托管 RDS 或远程 PostgreSQL：使用宿主机 pg_dump 并透传 PGSSLMODE
    PGSSLMODE="${DB_SSLMODE}" \
      pg_dump --enable-row-security -h "${DB_HOST}" -p "${DB_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -Fc -Z 6 -f "${BACKUP_TMP}" || rc=$?
    if (( rc == 0 )) && command -v pg_restore >/dev/null 2>&1; then
      pg_restore -l "${BACKUP_TMP}" >/dev/null 2>&1 || rc=$?
    fi
  fi
  unset PGPASSWORD
  return "${rc}"
}

if ! run_backup; then
  rm -f "${BACKUP_TMP}" "${BACKUP_FILE}"
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: pg_dump execution or archive verification failed!" >&2
  send_dingtalk_msg "【风帆告警】数据库备份失败" "- **数据库**: ${DB_NAME} (${DB_HOST}:${DB_PORT})"$'\n'"- **原因**: pg_dump 执行或归档校验失败"
  exit 1
fi

# 校验备份文件存在且字节数 > 0 后原子落盘
if [[ ! -s "${BACKUP_TMP}" ]]; then
  rm -f "${BACKUP_TMP}" "${BACKUP_FILE}"
  echo "[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: backup file is empty!" >&2
  send_dingtalk_msg "【风帆告警】数据库备份文件为空" "- **数据库**: ${DB_NAME}"$'\n'"- **文件**: ${BACKUP_FILE}"
  exit 1
fi
mv -f "${BACKUP_TMP}" "${BACKUP_FILE}"

chmod 600 "${BACKUP_FILE}" 2>/dev/null || true
FILE_SIZE="$(du -h "${BACKUP_FILE}" | awk '{print $1}')"
echo "[$(date '+%Y-%m-%d %H:%M:%S')] Backup succeeded: ${BACKUP_FILE} (${FILE_SIZE}, mode=0600)"
echo "[$(date '+%Y-%m-%d %H:%M:%S')] REMINDER: Keep SYSTEM_AES_KEY backed up separately in an isolated secret vault; DB dumps alone cannot decrypt stored API keys without it."

# 备份本地上传文件目录或命名 Docker 卷（默认自动发现 data-files / minio_data 卷，防止仅恢复数据库后知识库原文件丢失）
FILES_ARCHIVE_NOTE=""
if [[ "${SKIP_FILES_BACKUP}" != "true" ]]; then
  if [[ -n "${FILES_SOURCE_DIR}" ]]; then
    if [[ ! -d "${FILES_SOURCE_DIR}" ]]; then
      echo "[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: configured FILES_SOURCE_DIR does not exist: ${FILES_SOURCE_DIR}" >&2
      send_dingtalk_msg "【风帆告警】附件目录不存在" "- **目录**: ${FILES_SOURCE_DIR}"$'\n'"- **数据库备份**: 已成功 (${FILE_SIZE})"
      exit 1
    fi
    mkdir -p "${FILES_BACKUP_DIR}"
    chmod 700 "${FILES_BACKUP_DIR}" 2>/dev/null || true
    FILES_TAR="${FILES_BACKUP_DIR}/fengfan_files_${TIMESTAMP}.tar.gz"
    if tar -czf "${FILES_TAR}" -C "${FILES_SOURCE_DIR}" .; then
      chmod 600 "${FILES_TAR}" 2>/dev/null || true
      FILES_ARCHIVE_NOTE=" + files($(du -h "${FILES_TAR}" | awk '{print $1}'))"
      find "${FILES_BACKUP_DIR}" -maxdepth 1 -type f -name "fengfan_files_*.tar.gz" -mtime +"${RETENTION_DAYS}" -delete || true
    else
      rm -f "${FILES_TAR}"
      echo "[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: file directory archive failed (${FILES_SOURCE_DIR})!" >&2
      send_dingtalk_msg "【风帆告警】附件目录备份失败" "- **目录**: ${FILES_SOURCE_DIR}"$'\n'"- **数据库备份**: 已成功 (${FILE_SIZE})"
      exit 1
    fi
  else
    TARGET_VOLUMES=()
    if [[ -n "${FILES_DOCKER_VOLUME}" ]]; then
      IFS=',' read -r -a _raw_vols <<< "${FILES_DOCKER_VOLUME}"
      for v in "${_raw_vols[@]}"; do
        v="$(printf '%s' "${v}" | tr -d '[:space:]')"
        [[ -n "${v}" ]] && TARGET_VOLUMES+=("${v}")
      done
    else
      while IFS= read -r v; do
        [[ -n "${v}" ]] && TARGET_VOLUMES+=("${v}")
      done < <(discover_default_docker_volumes)
    fi

    if (( ${#TARGET_VOLUMES[@]} > 0 )); then
      mkdir -p "${FILES_BACKUP_DIR}"
      chmod 700 "${FILES_BACKUP_DIR}" 2>/dev/null || true
      for vol_name in "${TARGET_VOLUMES[@]}"; do
        if ! command -v docker >/dev/null 2>&1 || ! docker volume inspect "${vol_name}" >/dev/null 2>&1; then
          echo "[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: Docker volume '${vol_name}' not found!" >&2
          send_dingtalk_msg "【风帆告警】Docker 文件卷不存在" "- **卷名**: ${vol_name}"$'\n'"- **数据库备份**: 已成功 (${FILE_SIZE})"
          exit 1
        fi
        FILES_TAR="${FILES_BACKUP_DIR}/fengfan_vol_${vol_name}_${TIMESTAMP}.tar.gz"
        if docker run --rm -v "${vol_name}:/src:ro" -v "${FILES_BACKUP_DIR}:/dst" "${BUSYBOX_IMAGE}" \
          tar -czf "/dst/$(basename "${FILES_TAR}")" -C /src .; then
          chmod 600 "${FILES_TAR}" 2>/dev/null || true
          FILES_ARCHIVE_NOTE="${FILES_ARCHIVE_NOTE} + volume:${vol_name}($(du -h "${FILES_TAR}" | awk '{print $1}'))"
        else
          rm -f "${FILES_TAR}"
          echo "[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: Docker volume archive failed (${vol_name})!" >&2
          send_dingtalk_msg "【风帆告警】Docker 文件卷备份失败" "- **卷名**: ${vol_name}"$'\n'"- **数据库备份**: 已成功 (${FILE_SIZE})"
          exit 1
        fi
      done
      find "${FILES_BACKUP_DIR}" -maxdepth 1 -type f -name "fengfan_vol_*.tar.gz" -mtime +"${RETENTION_DAYS}" -delete || true
    else
      echo "[$(date '+%Y-%m-%d %H:%M:%S')] INFO: No local FILES_SOURCE_DIR or Docker file volumes (data-files / minio_data) detected; skipped file archive."
    fi
  fi
fi

warn_external_store_snapshots() {
  local running_containers=""
  if command -v docker >/dev/null 2>&1; then
    running_containers="$(docker ps --format '{{.Names}}' 2>/dev/null || true)"
  fi

  local neo4j_enabled_lc="${NEO4J_ENABLE:-}"
  neo4j_enabled_lc="${neo4j_enabled_lc,,}"
  if [[ "${neo4j_enabled_lc}" == "true" || "${neo4j_enabled_lc}" == "1" ]] || \
     printf '%s\n' "${running_containers}" | grep -qx 'fengfan-neo4j'; then
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] WARNING: NEO4J_ENABLE / fengfan-neo4j is active. This script backs up PostgreSQL and file volumes only; configure Neo4j native dump or neo4j-data volume snapshots separately." >&2
  fi

  local external_vectors=()
  local drv_raw="${RETRIEVE_DRIVER:-postgres}"
  local drv_item drv_lc
  IFS=',' read -r -a _drv_items <<< "${drv_raw}"
  for drv_item in "${_drv_items[@]}"; do
    drv_item="${drv_item#"${drv_item%%[![:space:]]*}"}"
    drv_item="${drv_item%"${drv_item##*[![:space:]]}"}"
    drv_lc="${drv_item,,}"
    case "${drv_lc}" in
      qdrant|milvus|weaviate)
        external_vectors+=("${drv_lc}")
        ;;
    esac
  done
  local svc_name
  for svc_name in qdrant milvus weaviate; do
    if printf '%s\n' "${running_containers}" | grep -qx "fengfan-${svc_name}"; then
      if [[ " ${external_vectors[*]+"${external_vectors[*]}"} " != *" ${svc_name} "* ]]; then
        external_vectors+=("${svc_name}")
      fi
    fi
  done
  if (( ${#external_vectors[@]} > 0 )); then
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] WARNING: Externalized vector store(s) detected (${external_vectors[*]}). This script does not snapshot qdrant_data / milvus_data / weaviate_data; configure vector store native snapshots or plan a full re-index after restore." >&2
  fi
}

warn_external_store_snapshots

# 清理超过 RETENTION_DAYS 的旧备份
DELETED_COUNT="$(find "${BACKUP_DIR}" -maxdepth 1 -type f -name "fengfan_${DB_NAME}_*.dump" -mtime +"${RETENTION_DAYS}" -print -delete | wc -l | tr -d ' ')"
echo "[$(date '+%Y-%m-%d %H:%M:%S')] Retention cleanup (> ${RETENTION_DAYS} days): removed ${DELETED_COUNT} old dump(s).${FILES_ARCHIVE_NOTE}"

if [[ "${NOTIFY_ON_SUCCESS}" == "true" ]]; then
  send_dingtalk_msg "【风帆运维】数据库每日备份完成" "- **文件**: \`${BACKUP_FILE}\`"$'\n'"- **大小**: ${FILE_SIZE}${FILES_ARCHIVE_NOTE}"$'\n'"- **清理过期备份**: ${DELETED_COUNT} 份（保留 ${RETENTION_DAYS} 天）"
fi
