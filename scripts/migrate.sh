#!/usr/bin/env bash
set -euo pipefail

# Get the script directory and project root
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

# Safe line-by-line .env parser (never execute arbitrary shell commands via `source .env`)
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

if [[ -f "${PROJECT_ROOT}/.env" ]]; then
    echo "Loading .env file safely from ${PROJECT_ROOT}/.env"
    load_env_safely "${PROJECT_ROOT}/.env"
fi

# Database connection details (can be overridden by environment variables)
DB_HOST="${DB_HOST:-localhost}"
DB_PORT="${DB_PORT:-5432}"
DB_USER="${DB_USER:-postgres}"
DB_PASSWORD="${DB_PASSWORD:-postgres}"
DB_NAME="${DB_NAME:-WeKnora}"
DB_SSLMODE="${DB_SSLMODE:-disable}"

# Use versioned migrations directory
MIGRATIONS_DIR="${MIGRATIONS_DIR:-migrations/versioned}"

# Check if migrate tool is installed
if ! command -v migrate >/dev/null 2>&1; then
    echo "Error: migrate tool is not installed" >&2
    echo "Install it with: go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest" >&2
    exit 1
fi

# Safe URL-encoding via os.environ (never interpolate untrusted credentials into python -c strings)
url_encode() {
    local raw="$1"
    local py_bin=""
    if command -v python3 >/dev/null 2>&1 && python3 -c "import sys" >/dev/null 2>&1; then
        py_bin="python3"
    elif command -v python >/dev/null 2>&1 && python -c "import sys" >/dev/null 2>&1; then
        py_bin="python"
    fi
    if [[ -n "${py_bin}" ]]; then
        MIGRATE_RAW_VAL="${raw}" "${py_bin}" -c 'import os, urllib.parse; print(urllib.parse.quote(os.environ["MIGRATE_RAW_VAL"], safe=""))'
        return
    fi
    # Pure-bash byte-level RFC 3986 fallback
    local LC_ALL=C i ch hex out=""
    for (( i = 0; i < ${#raw}; i++ )); do
        ch="${raw:i:1}"
        case "${ch}" in
            [a-zA-Z0-9.~_-]) out+="${ch}" ;;
            *) printf -v hex '%%%02X' "'${ch}"; out+="${hex}" ;;
        esac
    done
    printf '%s\n' "${out}"
}

redact_db_url() {
    printf '%s' "$1" | sed -E 's#(postgres(ql)?://[^:/@]+):[^@]*@#\1:******@#'
}

# Mirror internal/container/container.go: skip pgvector/pg_search embedding migrations
# when RETRIEVE_DRIVER is configured without postgres (e.g. qdrant, milvus, weaviate).
SKIP_EMBEDDING="false"
if [[ -n "${RETRIEVE_DRIVER:-}" ]]; then
    IFS=',' read -r -a _retrieve_drivers <<< "${RETRIEVE_DRIVER}"
    _has_postgres_driver="false"
    for _drv in "${_retrieve_drivers[@]}"; do
        _drv="${_drv#"${_drv%%[![:space:]]*}"}"
        _drv="${_drv%"${_drv##*[![:space:]]}"}"
        if [[ "${_drv}" == "postgres" ]]; then
            _has_postgres_driver="true"
            break
        fi
    done
    if [[ "${_has_postgres_driver}" != "true" ]]; then
        SKIP_EMBEDDING="true"
    fi
fi

# Construct the database URL while respecting explicit sslmode / DB_SSLMODE
if [[ -n "${DB_URL:-}" ]]; then
    if [[ "${DB_URL}" != *"sslmode="* ]]; then
        ENCODED_SSLMODE="$(url_encode "${DB_SSLMODE}")"
        if [[ "${DB_URL}" == *"?"* ]]; then
            DB_URL="${DB_URL}&sslmode=${ENCODED_SSLMODE}"
        else
            DB_URL="${DB_URL}?sslmode=${ENCODED_SSLMODE}"
        fi
    fi
else
    ENCODED_USER="$(url_encode "${DB_USER}")"
    ENCODED_PASSWORD="$(url_encode "${DB_PASSWORD}")"
    ENCODED_NAME="$(url_encode "${DB_NAME}")"
    ENCODED_SSLMODE="$(url_encode "${DB_SSLMODE}")"
    DB_URL="postgres://${ENCODED_USER}:${ENCODED_PASSWORD}@${DB_HOST}:${DB_PORT}/${ENCODED_NAME}?sslmode=${ENCODED_SSLMODE}"
fi

if [[ "${SKIP_EMBEDDING}" == "true" && "${DB_URL}" != *"app.skip_embedding="* ]]; then
    if [[ "${DB_URL}" == *"?"* ]]; then
        DB_URL="${DB_URL}&options=-c%20app.skip_embedding=true"
    else
        DB_URL="${DB_URL}?options=-c%20app.skip_embedding=true"
    fi
fi

REDACTED_DB_URL="$(redact_db_url "${DB_URL}")"

# Execute migration based on command
case "${1:-}" in
    up)
        echo "Running migrations up..."
        echo "DB_URL: ${REDACTED_DB_URL}"
        echo "DB_USER: ${DB_USER}"
        echo "DB_PASSWORD: ******"
        echo "DB_HOST: ${DB_HOST}"
        echo "DB_PORT: ${DB_PORT}"
        echo "DB_NAME: ${DB_NAME}"
        echo "DB_SSLMODE: ${DB_SSLMODE}"
        echo "RETRIEVE_DRIVER: ${RETRIEVE_DRIVER:-postgres} (skip_embedding=${SKIP_EMBEDDING})"
        echo "MIGRATIONS_DIR: ${MIGRATIONS_DIR}"
        migrate -path "${MIGRATIONS_DIR}" -database "${DB_URL}" up
        ;;
    down)
        if [[ -z "${2:-}" || ! "${2:-}" =~ ^[1-9][0-9]*$ ]]; then
            echo "Error: explicit positive step count is required for 'down' (to prevent wiping all migrations)." >&2
            echo "Usage: $0 down <steps> --confirm" >&2
            exit 1
        fi
        if [[ "${3:-}" != "--confirm" ]]; then
            echo "Error: destructive rollback requires --confirm (e.g. $0 down $2 --confirm)" >&2
            exit 1
        fi
        echo "Running migrations down ($2 step(s))..."
        migrate -path "${MIGRATIONS_DIR}" -database "${DB_URL}" down "$2"
        ;;
    create)
        if [[ -z "${2:-}" ]]; then
            echo "Error: Migration name is required" >&2
            echo "Usage: $0 create <migration_name>" >&2
            exit 1
        fi
        echo "Creating migration files for $2..."
        migrate create -ext sql -dir "${MIGRATIONS_DIR}" -seq "$2"
        echo "Created:"
        echo "  - ${MIGRATIONS_DIR}/$(ls -t "${MIGRATIONS_DIR}" | head -1)"
        echo "  - ${MIGRATIONS_DIR}/$(ls -t "${MIGRATIONS_DIR}" | head -2 | tail -1)"
        ;;
    version)
        echo "Checking current migration version..."
        migrate -path "${MIGRATIONS_DIR}" -database "${DB_URL}" version
        ;;
    force)
        if [[ -z "${2:-}" ]]; then
            echo "Error: Version number is required" >&2
            echo "Usage: $0 force <version>" >&2
            echo "Note: Use -1 to reset to no version (allows re-running all migrations)" >&2
            exit 1
        fi
        VERSION="$2"
        echo "Forcing migration version to ${VERSION}..."
        # Use env to pass the command, avoiding shell flag parsing issues with negative numbers
        env migrate -path "${MIGRATIONS_DIR}" -database "${DB_URL}" force -- "${VERSION}"
        ;;
    goto)
        if [[ -z "${2:-}" ]]; then
            echo "Error: Version number is required" >&2
            echo "Usage: $0 goto <version>" >&2
            exit 1
        fi
        echo "Migrating to version $2..."
        migrate -path "${MIGRATIONS_DIR}" -database "${DB_URL}" goto "$2"
        ;;
    *)
        echo "Usage: $0 {up|down|create <migration_name>|version|force <version>|goto <version>}" >&2
        exit 1
        ;;
esac

echo "Migration command completed successfully"
