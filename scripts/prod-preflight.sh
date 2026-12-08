#!/usr/bin/env bash
# Production P0 Security Preflight Gate for Fengfan Enterprise Platform.
#
# Run before `docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d`
# or Helm deployment to catch missing secrets, weak tokens, dev SSRF whitelists,
# missing gRPC auth/TLS, unauthenticated Eval-RAGAS, or local disk in multi-replica mode.
#
# Usage:
#   ./scripts/prod-preflight.sh [--env-file .env] [--strict-tls] [--multi-replica] [--allow-dev-ssrf]

set -euo pipefail

ENV_FILE=""
STRICT_TLS=0
MULTI_REPLICA=0
ALLOW_DEV_SSRF=0
FAILS=0
WARNS=0

usage() {
  cat <<'EOF'
Usage: ./scripts/prod-preflight.sh [OPTIONS]

Options:
  --env-file <path>  Load KEY=VALUE pairs from file before validating (safe parser, no eval)
  --strict-tls       Fail (instead of warn) when GRPC_TLS_ENABLED is not true
  --multi-replica    Fail when STORAGE_TYPE=local (multi-replica requires S3/OSS/COS/TOS/OBS/MinIO)
  --allow-dev-ssrf   Allow loopback/CGNAT entries in SSRF_WHITELIST* (for local dev verification only)
  -h, --help         Show this help
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --env-file) ENV_FILE="$2"; shift 2 ;;
    --strict-tls) STRICT_TLS=1; shift ;;
    --multi-replica) MULTI_REPLICA=1; shift ;;
    --allow-dev-ssrf) ALLOW_DEV_SSRF=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "ERROR: unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

# Safe .env loader (never executes shell commands inside values).
load_env_file() {
  local f="$1"
  if [ ! -f "$f" ]; then
    echo "[FAIL] env file not found: $f" >&2
    exit 1
  fi
  local line key val
  while IFS= read -r line || [ -n "$line" ]; do
    line="${line%$'\r'}"
    line="${line#"${line%%[![:space:]]*}"}"
    [ -z "$line" ] && continue
    case "$line" in \#*) continue ;; esac
    case "$line" in export[[:space:]]*) line="${line#export}"; line="${line#"${line%%[![:space:]]*}"}" ;; esac
    case "$line" in *=*) ;; *) continue ;; esac
    key="${line%%=*}"
    val="${line#*=}"
    key="${key%"${key##*[![:space:]]}"}"
    case "$key" in ''|*[!A-Za-z0-9_]*) continue ;; esac
    val="${val#"${val%%[![:space:]]*}"}"
    val="${val%"${val##*[![:space:]]}"}"
    if [ "${#val}" -ge 2 ]; then
      case "$val" in
        \"*\") val="${val#\"}"; val="${val%\"}" ;;
        \'*\') val="${val#\'}"; val="${val%\'}" ;;
        *)
          # Strip trailing inline comment separated by whitespace + '#'
          val="$(printf '%s' "$val" | sed -E 's/[[:space:]]+#.*$//')"
          ;;
      esac
    fi
    # Do not overwrite variables explicitly passed via process environment
    if [ -z "${!key+x}" ]; then
      export "$key=$val"
    fi
  done <"$f"
}

if [ -n "$ENV_FILE" ]; then
  load_env_file "$ENV_FILE"
fi

pass() { printf '[PASS] %s\n' "$1"; }
warn() { printf '[WARN] %s\n' "$1"; WARNS=$((WARNS + 1)); }
fail() { printf '[FAIL] %s\n' "$1"; FAILS=$((FAILS + 1)); }

is_weak_secret() {
  local lower
  lower="$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')"
  case "$lower" in
    ""|"changeme"|"change-me"|"secret"|"password"|"postgres"|"weknora"|"minioadmin"|"your-jwt-secret-key"|"weknora-jwt-secret")
      return 0 ;;
    *changeme*|*change-me*|*your-secret*|*your-token*|*your-minio*|*replace-me*|*placeholder*)
      return 0 ;;
    *)
      return 1 ;;
  esac
}

echo "=== Fengfan Production P0 Security Preflight ==="

# 1. Core production mode & auth toggles
gin_mode="$(printf '%s' "${GIN_MODE:-release}" | tr '[:upper:]' '[:lower:]')"
if [ "$gin_mode" = "release" ]; then
  pass "GIN_MODE=release"
else
  fail "GIN_MODE must be 'release' in production (got '${GIN_MODE:-}')"
fi

if [ "$(printf '%s' "${DISABLE_REGISTRATION:-true}" | tr '[:upper:]' '[:lower:]')" = "true" ]; then
  pass "DISABLE_REGISTRATION=true"
else
  fail "DISABLE_REGISTRATION should be 'true' in production (got '${DISABLE_REGISTRATION:-}')"
fi

if [ "$(printf '%s' "${WEKNORA_AUTH_COMPLEX_PASSWORD_ENABLED:-true}" | tr '[:upper:]' '[:lower:]')" = "true" ]; then
  pass "WEKNORA_AUTH_COMPLEX_PASSWORD_ENABLED=true"
else
  fail "WEKNORA_AUTH_COMPLEX_PASSWORD_ENABLED must be 'true' in production"
fi

if [ "$(printf '%s' "${ENABLE_DEMO_SEED:-false}" | tr '[:upper:]' '[:lower:]')" = "false" ]; then
  pass "ENABLE_DEMO_SEED=false"
else
  fail "ENABLE_DEMO_SEED must be 'false' in production"
fi

if [ "$(printf '%s' "${AUTO_RECOVER_DIRTY:-false}" | tr '[:upper:]' '[:lower:]')" = "false" ]; then
  pass "AUTO_RECOVER_DIRTY=false"
else
  fail "AUTO_RECOVER_DIRTY must be 'false' in production (prevents blind dirty migration recovery)"
fi

# 2. Cryptographic & DB/Redis secrets
jwt="${JWT_SECRET:-}"
if [ "${#jwt}" -ge 16 ] && ! is_weak_secret "$jwt"; then
  pass "JWT_SECRET configured (len=${#jwt} >= 16)"
else
  fail "JWT_SECRET must be a strong secret of at least 16 bytes"
fi

aes="${SYSTEM_AES_KEY:-}"
if [ "${#aes}" -eq 32 ] && ! is_weak_secret "$aes" && [ "$aes" != "00000000000000000000000000000000" ]; then
  pass "SYSTEM_AES_KEY configured (exact 32 bytes for AES-256)"
else
  fail "SYSTEM_AES_KEY must be a strong non-zero key of exactly 32 bytes (got len=${#aes})"
fi

db_pw="${DB_PASSWORD:-}"
if [ "${#db_pw}" -ge 12 ] && ! is_weak_secret "$db_pw"; then
  pass "DB_PASSWORD configured (len=${#db_pw} >= 12)"
else
  fail "DB_PASSWORD must be a strong password of at least 12 characters"
fi

redis_pw="${REDIS_PASSWORD:-}"
if [ "${#redis_pw}" -ge 12 ] && ! is_weak_secret "$redis_pw"; then
  pass "REDIS_PASSWORD configured (len=${#redis_pw} >= 12)"
else
  fail "REDIS_PASSWORD must be a strong password of at least 12 characters"
fi

# 3. App <-> DocReader gRPC Token & TLS/mTLS
doc_req_auth="$(printf '%s' "${DOCREADER_REQUIRE_AUTH:-true}" | tr '[:upper:]' '[:lower:]')"
grpc_tok="${GRPC_AUTH_TOKEN:-}"
if [ "$doc_req_auth" = "true" ]; then
  if [ "${#grpc_tok}" -ge 16 ] && ! is_weak_secret "$grpc_tok"; then
    pass "DocReader gRPC auth enabled (DOCREADER_REQUIRE_AUTH=true, GRPC_AUTH_TOKEN len=${#grpc_tok})"
  else
    fail "GRPC_AUTH_TOKEN must be a strong token >= 16 bytes when DOCREADER_REQUIRE_AUTH=true"
  fi
else
  fail "DOCREADER_REQUIRE_AUTH must be 'true' in production (got '$doc_req_auth')"
fi

grpc_tls="$(printf '%s' "${GRPC_TLS_ENABLED:-false}" | tr '[:upper:]' '[:lower:]')"
if [ "$grpc_tls" = "true" ]; then
  tls_ok=1
  for var in GRPC_TLS_CA GRPC_TLS_CERT GRPC_TLS_KEY; do
    p="${!var:-}"
    if [ -z "$p" ]; then
      if [ "$var" = "GRPC_TLS_CA" ]; then
        warn "GRPC_TLS_CA is unset (relying on system trust store)"
      else
        fail "$var must be set when GRPC_TLS_ENABLED=true"
        tls_ok=0
      fi
    elif [ ! -r "$p" ]; then
      fail "$var points to unreadable file: $p"
      tls_ok=0
    fi
  done
  if [ "$tls_ok" -eq 1 ]; then
    pass "DocReader gRPC TLS enabled and cert/key files readable"
  fi
else
  if [ "$STRICT_TLS" -eq 1 ]; then
    fail "GRPC_TLS_ENABLED must be 'true' under --strict-tls (run ./scripts/gen-grpc-tls.sh)"
  else
    warn "GRPC_TLS_ENABLED is not 'true'; enable gRPC TLS/mTLS in multi-host production (scripts/gen-grpc-tls.sh)"
  fi
fi

# 4. Eval-RAGAS sidecar Bearer token
eval_url="${EVAL_RAGAS_URL:-}"
eval_key="${EVAL_RAGAS_API_KEY:-}"
if [ -n "$eval_url" ]; then
  if [ "${#eval_key}" -ge 16 ] && ! is_weak_secret "$eval_key"; then
    pass "EVAL_RAGAS_API_KEY configured for EVAL_RAGAS_URL (len=${#eval_key})"
  else
    fail "EVAL_RAGAS_API_KEY must be >= 16 bytes when EVAL_RAGAS_URL is set"
  fi
else
  pass "EVAL_RAGAS_URL unset (sidecar disabled)"
fi

# 5. SSRF whitelist hygiene
combined_ssrf="${SSRF_WHITELIST:-},${SSRF_WHITELIST_EXTRA:-}"
bad_ssrf=""
IFS=',' read -r -a ssrf_items <<<"$combined_ssrf"
for item in "${ssrf_items[@]}"; do
  item="$(printf '%s' "$item" | tr '[:upper:]' '[:lower:]' | sed -E 's/^[[:space:]]+//; s/[[:space:]]+$//; s/\.+$//')"
  [ -z "$item" ] && continue
  case "$item" in
    "*.svc.cluster.local"|"*.svc"|"*"|"0.0.0.0/0"|"::/0"|"169.254.0.0/16"|"169.254.169.254"|"metadata.google.internal"|"metadata.aws.internal"|"metadata.tencentyun.com")
      bad_ssrf="${bad_ssrf} ${item}"
      ;;
    "localhost"|"127.0.0.1"|"127.0.0.0/8"|"::1")
      if [ "$ALLOW_DEV_SSRF" -ne 1 ]; then
        bad_ssrf="${bad_ssrf} ${item}"
      fi
      ;;
  esac
done
if [ -n "$bad_ssrf" ]; then
  fail "Dangerous production SSRF_WHITELIST* entries detected:${bad_ssrf}"
else
  pass "SSRF whitelist entries clean"
fi

# 6. Storage backend & multi-replica check
storage="$(printf '%s' "${STORAGE_TYPE:-local}" | tr '[:upper:]' '[:lower:]')"
case "$storage" in
  local)
    if [ "$MULTI_REPLICA" -eq 1 ]; then
      fail "STORAGE_TYPE=local is forbidden under --multi-replica; use s3/oss/cos/tos/obs/minio"
    else
      warn "STORAGE_TYPE=local is suitable for single-node only; switch to s3/oss/cos/minio before scaling replicas"
    fi
    ;;
  minio)
    if is_weak_secret "${MINIO_ACCESS_KEY_ID:-}" || is_weak_secret "${MINIO_SECRET_ACCESS_KEY:-}"; then
      fail "STORAGE_TYPE=minio requires strong non-default MINIO_ACCESS_KEY_ID and MINIO_SECRET_ACCESS_KEY"
    else
      pass "STORAGE_TYPE=minio credentials configured"
    fi
    ;;
  s3|oss|cos|tos|obs)
    pass "STORAGE_TYPE=${storage} (shared object storage)"
    ;;
  *)
    fail "Unknown STORAGE_TYPE='${storage}'"
    ;;
esac

# 7. CORS & Docker sandbox hardening
if [ "${CORS_ALLOWED_ORIGINS:-}" = "*" ]; then
  fail "CORS_ALLOWED_ORIGINS must not be '*' in production"
else
  pass "CORS_ALLOWED_ORIGINS safe"
fi

if [ "$(printf '%s' "${WEKNORA_SANDBOX_DOCKER_ENABLED:-false}" | tr '[:upper:]' '[:lower:]')" = "true" ]; then
  fail "WEKNORA_SANDBOX_DOCKER_ENABLED must be 'false' in production (docker.sock = host root)"
else
  pass "WEKNORA_SANDBOX_DOCKER_ENABLED=false"
fi

echo "=== Preflight summary: ${FAILS} FAIL, ${WARNS} WARN ==="
if [ "$FAILS" -gt 0 ]; then
  exit 1
fi
exit 0
