ARG PYTHON_IMAGE=python:3.11-slim
ARG BASE_IMAGE=${PYTHON_IMAGE}
FROM ${BASE_IMAGE}

ARG APT_MIRROR=""
ARG DEBIAN_MIRROR=""
ARG PIP_INDEX_URL=""
ARG PYPI_MIRROR=""

RUN MIRROR_RAW="${APT_MIRROR:-$DEBIAN_MIRROR}"; \
    if [ -n "$MIRROR_RAW" ]; then \
        MIRROR_HOST="${MIRROR_RAW#http://}"; MIRROR_HOST="${MIRROR_HOST#https://}"; MIRROR_HOST="${MIRROR_HOST%%/debian*}"; MIRROR_HOST="${MIRROR_HOST%/}"; \
        if [ -f /etc/apt/sources.list.d/debian.sources ]; then \
            sed -i "s@deb.debian.org@${MIRROR_HOST}@g; s@security.debian.org@${MIRROR_HOST}@g" /etc/apt/sources.list.d/debian.sources; \
        elif [ -f /etc/apt/sources.list ]; then \
            sed -i "s@deb.debian.org@${MIRROR_HOST}@g; s@security.debian.org@${MIRROR_HOST}@g" /etc/apt/sources.list; \
        fi; \
    fi

WORKDIR /app
COPY requirements.txt .
RUN PIP_MIRROR_URL="${PIP_INDEX_URL:-$PYPI_MIRROR}"; \
    PIP_OPT=""; \
    if [ -n "$PIP_MIRROR_URL" ]; then \
        PIP_HOST="$(printf '%s' "$PIP_MIRROR_URL" | sed -E 's@^https?://([^/:]+).*@\1@')"; \
        PIP_OPT="-i $PIP_MIRROR_URL --trusted-host $PIP_HOST"; \
    fi && \
    pip install --no-cache-dir $PIP_OPT -r requirements.txt

COPY . .
RUN PIP_MIRROR_URL="${PIP_INDEX_URL:-$PYPI_MIRROR}"; \
    if [ -n "$PIP_MIRROR_URL" ]; then \
        PIP_HOST="$(printf '%s' "$PIP_MIRROR_URL" | sed -E 's@^https?://([^/:]+).*@\1@')"; \
        PIP_INDEX_URL="$PIP_MIRROR_URL" PIP_TRUSTED_HOST="$PIP_HOST" pip install --no-cache-dir -e .; \
    else \
        pip install --no-cache-dir -e .; \
    fi

RUN groupadd -g 10001 mcpuser && \
    useradd -u 10001 -g mcpuser -m -d /home/mcpuser -s /usr/sbin/nologin mcpuser && \
    chown -R 10001:10001 /app /home/mcpuser

ENV HOME=/home/mcpuser
ENV MCP_HOST=0.0.0.0
ENV MCP_PORT=8000
ENV WEKNORA_BASE_URL=http://app:8080/api/v1
# Set MCP_SERVER_AUTH_TOKEN at runtime; HTTP transport refuses to start without it.

EXPOSE 8000

USER 10001:10001

CMD ["weknora-mcp-server", "--transport", "http", "--host", "0.0.0.0", "--port", "8000"]
