# Air-gapped / intranet parameterized base images & package mirrors (Task 216 / A122)
ARG NODE_IMAGE=node:24-bookworm-slim@sha256:ba849c60be29959425b8734d57b8b4b7d56f98edd9504c9af091d5281095a71e
ARG GOLANG_IMAGE=golang:1.26-bookworm
ARG DEBIAN_IMAGE=debian:12.12-slim

# Build extension and daemon from the same pinned source on the runtime architecture.
FROM --platform=$TARGETPLATFORM ${NODE_IMAGE} AS browserskill
WORKDIR /build
# Use the same optional Debian mirror as the Go builder and runtime stages.
ARG APK_MIRROR_ARG=""
ARG APT_MIRROR=""
ARG DEBIAN_MIRROR=""
ARG WITH_BROWSERSKILL=1
ARG BROWSERSKILL_GIT_URL="https://github.com/Tencent/BrowserSkill.git"
ARG NPM_REGISTRY=""
ARG CARGO_REGISTRIES_CRATES_IO_INDEX=""
ARG RUSTUP_DIST_SERVER=""
ARG RUSTUP_UPDATE_ROOT=""
ARG RUSTUP_INIT_URL="https://sh.rustup.rs"
RUN if [ "$WITH_BROWSERSKILL" = "1" ]; then \
        MIRROR_RAW="${APK_MIRROR_ARG:-${APT_MIRROR:-${DEBIAN_MIRROR:-}}}"; \
        if [ -n "$MIRROR_RAW" ]; then \
            MIRROR_HOST="${MIRROR_RAW#http://}"; MIRROR_HOST="${MIRROR_HOST#https://}"; MIRROR_HOST="${MIRROR_HOST%%/debian*}"; MIRROR_HOST="${MIRROR_HOST%/}"; \
            sed -i "s@deb.debian.org@${MIRROR_HOST}@g; s@security.debian.org@${MIRROR_HOST}@g" /etc/apt/sources.list.d/debian.sources; \
        fi && \
        apt-get update && \
        apt-get install -y --no-install-recommends git python3 ca-certificates curl build-essential cmake pkg-config && \
        rm -rf /var/lib/apt/lists/*; \
    else \
        mkdir -p /opt/weknora/browserskill; \
    fi
ENV RUSTUP_HOME=/usr/local/rustup CARGO_HOME=/usr/local/cargo \
    RUSTUP_DIST_SERVER=${RUSTUP_DIST_SERVER} RUSTUP_UPDATE_ROOT=${RUSTUP_UPDATE_ROOT} \
    BROWSERSKILL_GIT_URL=${BROWSERSKILL_GIT_URL} NPM_REGISTRY=${NPM_REGISTRY} \
    CARGO_REGISTRIES_CRATES_IO_INDEX=${CARGO_REGISTRIES_CRATES_IO_INDEX}
ENV PATH=/usr/local/cargo/bin:$PATH
COPY scripts/build_browserskill.sh scripts/browserskill-release.json ./scripts/
ARG TARGETOS
ARG TARGETARCH
RUN if [ "$WITH_BROWSERSKILL" = "1" ]; then \
        curl --proto '=https' --tlsv1.2 -sSf "${RUSTUP_INIT_URL}" | sh -s -- -y --profile minimal --default-toolchain stable && \
        bash scripts/build_browserskill.sh /opt/weknora/browserskill "${TARGETOS}/${TARGETARCH}"; \
    fi

# Build stage
FROM ${GOLANG_IMAGE} AS builder

WORKDIR /app

# 通过构建参数接收敏感信息（默认开启 GOSUMDB 校验；纯离线内网构建可显式传 --build-arg GOSUMDB_ARG=off）
ARG GOPRIVATE_ARG
ARG GOPROXY_ARG
ARG GOSUMDB_ARG=sum.golang.org
ARG APK_MIRROR_ARG=""
ARG APT_MIRROR=""
ARG DEBIAN_MIRROR=""

# 设置Go环境变量
ENV GOPRIVATE=${GOPRIVATE_ARG}
ENV GOPROXY=${GOPROXY_ARG}
ENV GOSUMDB=${GOSUMDB_ARG}

# Install dependencies
RUN MIRROR_RAW="${APK_MIRROR_ARG:-${APT_MIRROR:-${DEBIAN_MIRROR:-}}}"; \
    if [ -n "$MIRROR_RAW" ]; then \
        MIRROR_HOST="${MIRROR_RAW#http://}"; MIRROR_HOST="${MIRROR_HOST#https://}"; MIRROR_HOST="${MIRROR_HOST%%/debian*}"; MIRROR_HOST="${MIRROR_HOST%/}"; \
        sed -i "s@deb.debian.org@${MIRROR_HOST}@g; s@security.debian.org@${MIRROR_HOST}@g" /etc/apt/sources.list.d/debian.sources; \
    fi && \
    apt-get update && \
    apt-get install -y git build-essential libsqlite3-dev curl && \
    rm -rf /var/lib/apt/lists/*

# Install migrate tool (pinned to match go.mod version for reproducible builds)
ARG MIGRATE_VERSION=v4.19.1
RUN go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@${MIGRATE_VERSION}

# Copy go mod files. go.mod replace-points anydoc at ./third_party/anydoc-go,
# so that module's go.mod must exist before `go mod download`.
COPY go.mod go.sum ./
COPY third_party/anydoc-go/go.mod third_party/anydoc-go/go.mod
RUN --mount=type=cache,target=/go/pkg/mod \
    for attempt in 1 2 3 4; do GODEBUG=http2client=0 go mod download && break || sleep 2; done && \
    GODEBUG=http2client=0 go mod download
ARG WITH_DUCKDB_EXT=1
ARG DUCKDB_EXTENSION_REPO=""
COPY cmd/download cmd/download
RUN --mount=type=cache,target=/go/pkg/mod \
    mkdir -p /root/.duckdb && \
    WITH_DUCKDB_EXT="${WITH_DUCKDB_EXT}" DUCKDB_EXTENSION_REPO="${DUCKDB_EXTENSION_REPO}" GODEBUG=http2client=0 go run cmd/download/duckdb/duckdb.go
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod bash ./scripts/copy-licenses.sh /license-bundle

# Get version and commit info for build injection
ARG VERSION_ARG
ARG COMMIT_ID_ARG
ARG BUILD_TIME_ARG

# Set build-time variables
ENV VERSION=${VERSION_ARG}
ENV COMMIT_ID=${COMMIT_ID_ARG}
ENV BUILD_TIME=${BUILD_TIME_ARG}

# Link the anydoc parser engine (office docs converted in-process, no
# Python docreader). Default on so Hub / compose images ship a working
# engine; pass WITH_ANYDOC=0 to skip the Rust toolchain (~few minutes and
# ~1 GB of build-stage layers).
ARG WITH_ANYDOC=1
ARG ANYDOC_CRATE_URL=""
ARG CARGO_REGISTRIES_CRATES_IO_INDEX=""
ARG RUSTUP_DIST_SERVER=""
ARG RUSTUP_UPDATE_ROOT=""
ARG RUSTUP_INIT_URL="https://sh.rustup.rs"
ENV RUSTUP_HOME=/usr/local/rustup CARGO_HOME=/usr/local/cargo \
    RUSTUP_DIST_SERVER=${RUSTUP_DIST_SERVER} RUSTUP_UPDATE_ROOT=${RUSTUP_UPDATE_ROOT} \
    ANYDOC_CRATE_URL=${ANYDOC_CRATE_URL} CARGO_REGISTRIES_CRATES_IO_INDEX=${CARGO_REGISTRIES_CRATES_IO_INDEX}
ENV PATH=/usr/local/cargo/bin:$PATH
RUN --mount=type=cache,target=/usr/local/cargo/registry \
    --mount=type=cache,target=/usr/local/cargo/git \
    if [ "$WITH_ANYDOC" = "1" ]; then \
        curl --proto '=https' --tlsv1.2 -sSf "${RUSTUP_INIT_URL}" \
            | sh -s -- -y --profile minimal --default-toolchain stable && \
        ./scripts/build-anydoc-lib.sh; \
    fi

# Build the application with version info. Mount the Go build cache as well as
# the module cache: `COPY . .` invalidates this layer on every source change,
# and without the mount each rebuild regenerates the whole compile cache inside
# the layer (~2.7 GB), which occupies disk locally and is uploaded to the CI
# layer cache. Mounted, the cache lives outside the layer and repeated builds
# reuse compiled objects instead of recompiling from scratch. Read the Go
# version in this builder so host machines without Go still report it correctly.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    export GO_VERSION="$(go version)"; \
    if [ "$WITH_ANYDOC" = "1" ]; then \
        make build-prod GO_BUILD_TAGS="anydoc,sqlite_fts5"; \
    else \
        make build-prod GO_BUILD_TAGS="sqlite_fts5"; \
    fi
RUN --mount=type=cache,target=/go/pkg/mod cp -r /go/pkg/mod/github.com/yanyiwu/ /app/yanyiwu/

# Final stage
FROM ${DEBIAN_IMAGE}

WORKDIR /app

ARG APK_MIRROR_ARG=""
ARG APT_MIRROR=""
ARG DEBIAN_MIRROR=""
ARG PIP_INDEX_URL=""
ARG PYPI_MIRROR=""

# Pairing derives the gateway URL from the user's page origin by default.
ENV BROWSERSKILL_BINARY=/opt/weknora/browserskill/bsk \
    BROWSERSKILL_EXTENSION_PATH=/opt/weknora/browserskill/browser-skill-weknora-0.4.1.zip
COPY --from=browserskill /opt/weknora/browserskill /opt/weknora/browserskill

# Create a non-root user first
RUN useradd -m -s /bin/bash appuser

# Apply mirror BEFORE any apt-get update so strict air-gapped builds never hit public deb.debian.org
RUN MIRROR_RAW="${APK_MIRROR_ARG:-${APT_MIRROR:-${DEBIAN_MIRROR:-}}}"; \
    if [ -n "$MIRROR_RAW" ]; then \
        MIRROR_HOST="${MIRROR_RAW#http://}"; MIRROR_HOST="${MIRROR_HOST#https://}"; MIRROR_HOST="${MIRROR_HOST%%/debian*}"; MIRROR_HOST="${MIRROR_HOST%/}"; \
        sed -i "s@deb.debian.org@${MIRROR_HOST}@g; s@security.debian.org@${MIRROR_HOST}@g" /etc/apt/sources.list.d/debian.sources; \
    else \
        apt-get update && \
        apt-get install -y --no-install-recommends ca-certificates && \
        rm -rf /var/lib/apt/lists/* && \
        sed -i "s@http://@https://@g" /etc/apt/sources.list.d/debian.sources; \
    fi && \
    apt-get -o Acquire::Retries=3 -o Acquire::http::Pipeline-Depth=0 update && \
    apt-get -o Acquire::Retries=3 -o Acquire::http::Pipeline-Depth=0 install -y --fix-missing --no-install-recommends \
        ca-certificates libssl3 libffi8 postgresql-client default-mysql-client tzdata sed curl bash wget \
        libsqlite3-0 \
        python3 python3-pip \
        nodejs npm \
        gosu \
        ffmpeg qpdf && \
    PIP_MIRROR_URL="${PIP_INDEX_URL:-$PYPI_MIRROR}" && \
    PIP_INDEX_OPT="" && \
    if [ -n "$PIP_MIRROR_URL" ]; then \
        PIP_HOST="$(printf '%s' "$PIP_MIRROR_URL" | sed -E 's@^https?://([^/:]+).*@\1@')"; \
        PIP_INDEX_OPT="-i $PIP_MIRROR_URL --trusted-host $PIP_HOST"; \
    fi && \
    python3 -m pip install --break-system-packages $PIP_INDEX_OPT --upgrade pip setuptools wheel uv && \
    mkdir -p /home/appuser/.local/bin && \
    if [ -x /usr/local/bin/uvx ]; then \
        ln -sf /usr/local/bin/uvx /home/appuser/.local/bin/uvx; \
    elif command -v uvx >/dev/null 2>&1; then \
        ln -sf "$(command -v uvx)" /usr/local/bin/uvx && \
        ln -sf "$(command -v uvx)" /home/appuser/.local/bin/uvx; \
    fi && \
    chown -R appuser:appuser /home/appuser && \
    apt-get clean && \
    rm -rf /var/lib/apt/lists/*

# Create data directories and set permissions
RUN mkdir -p /data/files && \
    chown -R appuser:appuser /app /data/files

# Copy migrate tool from builder stage
COPY --from=builder /go/bin/migrate /usr/local/bin/
COPY --from=builder /app/yanyiwu/ /go/pkg/mod/github.com/yanyiwu/

# Copy the binary from the builder stage
COPY --from=builder --chown=appuser:appuser /app/config ./config
COPY --from=builder --chown=appuser:appuser /app/scripts ./scripts
COPY --from=builder --chown=appuser:appuser /app/migrations ./migrations
COPY --from=builder --chown=appuser:appuser /app/docs/enterprise/eval ./docs/enterprise/eval
RUN mkdir -p ./dataset/samples && chown -R appuser:appuser ./dataset
COPY --from=builder --chown=appuser:appuser /root/.duckdb /home/appuser/.duckdb
COPY --from=builder --chown=appuser:appuser /app/fengfan .
RUN ln -sf /app/fengfan /app/WeKnora && chown -h appuser:appuser /app/WeKnora
COPY --from=builder --chown=appuser:appuser /license-bundle/ ./

# Copy and make entrypoint script executable
COPY --from=builder --chown=appuser:appuser /app/scripts/docker-entrypoint.sh ./scripts/docker-entrypoint.sh

# Make scripts executable
RUN chmod +x ./scripts/*.sh

# Expose ports
EXPOSE 8080


ENTRYPOINT ["./scripts/docker-entrypoint.sh"]
CMD ["./fengfan"]
