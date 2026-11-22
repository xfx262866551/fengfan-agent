FROM python:3.11-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    MCP_HOST=0.0.0.0 \
    MCP_TRANSPORT=http \
    ERP_ADAPTER=mock

RUN groupadd --gid 10001 mcpuser && \
    useradd --uid 10001 --gid 10001 --create-home --shell /usr/sbin/nologin mcpuser

WORKDIR /app

COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY --chown=mcpuser:mcpuser . .

USER mcpuser

EXPOSE 8021

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["python", "-c", "import os, urllib.request; port = os.getenv('PORT') or os.getenv('MCP_SERVER_PORT') or os.getenv('MCP_PORT') or '8021'; urllib.request.urlopen(f'http://127.0.0.1:{port}/healthz', timeout=3)"]

CMD ["sh", "-c", "exec python server.py --transport \"${MCP_TRANSPORT:-http}\" --host \"${MCP_HOST:-0.0.0.0}\" --port \"${PORT:-${MCP_SERVER_PORT:-${MCP_PORT:-8021}}}\""]
