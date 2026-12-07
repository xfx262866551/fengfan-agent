ARG PYTHON_IMAGE=python:3.12-slim
ARG BASE_IMAGE=${PYTHON_IMAGE}
FROM ${BASE_IMAGE}

ARG APT_MIRROR=""
ARG DEBIAN_MIRROR=""
ARG PIP_INDEX_URL=""
ARG PYPI_MIRROR=""

WORKDIR /app
ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    EVAL_RAGAS_HOST=0.0.0.0 \
    EVAL_RAGAS_PORT=8022

RUN MIRROR_RAW="${APT_MIRROR:-$DEBIAN_MIRROR}"; \
    if [ -n "$MIRROR_RAW" ]; then \
        MIRROR_HOST="${MIRROR_RAW#http://}"; MIRROR_HOST="${MIRROR_HOST#https://}"; MIRROR_HOST="${MIRROR_HOST%%/debian*}"; MIRROR_HOST="${MIRROR_HOST%/}"; \
        if [ -f /etc/apt/sources.list.d/debian.sources ]; then \
            sed -i "s@deb.debian.org@${MIRROR_HOST}@g; s@security.debian.org@${MIRROR_HOST}@g" /etc/apt/sources.list.d/debian.sources; \
        elif [ -f /etc/apt/sources.list ]; then \
            sed -i "s@deb.debian.org@${MIRROR_HOST}@g; s@security.debian.org@${MIRROR_HOST}@g" /etc/apt/sources.list; \
        fi; \
    fi

COPY requirements.txt /app/requirements.txt
RUN PIP_MIRROR_URL="${PIP_INDEX_URL:-$PYPI_MIRROR}"; \
    PIP_OPT=""; \
    if [ -n "$PIP_MIRROR_URL" ]; then \
        PIP_HOST="$(printf '%s' "$PIP_MIRROR_URL" | sed -E 's@^https?://([^/:]+).*@\1@')"; \
        PIP_OPT="-i $PIP_MIRROR_URL --trusted-host $PIP_HOST"; \
    fi && \
    pip install --no-cache-dir $PIP_OPT -r /app/requirements.txt

COPY app.py /app/app.py

RUN useradd --create-home --shell /usr/sbin/nologin evaluser \
    && chown -R evaluser:evaluser /app
USER evaluser

EXPOSE 8022
HEALTHCHECK --interval=30s --timeout=5s --retries=3 --start-period=10s \
  CMD python -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8022/healthz', timeout=3)"

CMD ["python", "app.py"]
