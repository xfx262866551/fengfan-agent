ARG PYTHON_IMAGE=python:3.11-slim
ARG BASE_IMAGE=${PYTHON_IMAGE}
FROM ${BASE_IMAGE}

ARG APT_MIRROR=""
ARG DEBIAN_MIRROR=""
ARG PIP_INDEX_URL=""
ARG PYPI_MIRROR=""

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    MCP_HOST=0.0.0.0 \
    MCP_TRANSPORT=http \
    ERP_ADAPTER=mock

RUN MIRROR_RAW="${APT_MIRROR:-$DEBIAN_MIRROR}"; \
    if [ -n "$MIRROR_RAW" ]; then \
        MIRROR_HOST="${MIRROR_RAW#http://}"; MIRROR_HOST="${MIRROR_HOST#https://}"; MIRROR_HOST="${MIRROR_HOST%%/debian*}"; MIRROR_HOST="${MIRROR_HOST%/}"; \
        if [ -f /etc/apt/sources.list.d/debian.sources ]; then \
            sed -i "s@deb.debian.org@${MIRROR_HOST}@g; s@security.debian.org@${MIRROR_HOST}@g" /etc/apt/sources.list.d/debian.sources; \
        elif [ -f /etc/apt/sources.list ]; then \
            sed -i "s@deb.debian.org@${MIRROR_HOST}@g; s@security.debian.org@${MIRROR_HOST}@g" /etc/apt/sources.list; \
        fi; \
    fi && \
    groupadd --gid 10001 mcpuser && \
    useradd --uid 10001 --gid 10001 --create-home --shell /usr/sbin/nologin mcpuser

WORKDIR /app

COPY requirements.txt .
RUN PIP_MIRROR_URL="${PIP_INDEX_URL:-$PYPI_MIRROR}"; \
    PIP_OPT=""; \
    if [ -n "$PIP_MIRROR_URL" ]; then \
        PIP_HOST="$(printf '%s' "$PIP_MIRROR_URL" | sed -E 's@^https?://([^/:]+).*@\1@')"; \
        PIP_OPT="-i $PIP_MIRROR_URL --trusted-host $PIP_HOST"; \
    fi && \
    pip install --no-cache-dir $PIP_OPT -r requirements.txt

COPY --chown=mcpuser:mcpuser . .

USER mcpuser

EXPOSE 8021

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["python", "-c", "import os, urllib.request; port = os.getenv('PORT') or os.getenv('MCP_SERVER_PORT') or os.getenv('MCP_PORT') or '8021'; urllib.request.urlopen(f'http://127.0.0.1:{port}/healthz', timeout=3)"]

CMD ["sh", "-c", "exec python server.py --transport \"${MCP_TRANSPORT:-http}\" --host \"${MCP_HOST:-0.0.0.0}\" --port \"${PORT:-${MCP_SERVER_PORT:-${MCP_PORT:-8021}}}\""]
