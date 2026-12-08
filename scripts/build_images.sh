#!/bin/bash
# 该脚本用于从源码构建WeKnora的所有Docker镜像

# 设置颜色
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
BLUE='\033[0;34m'
NC='\033[0m' # 无颜色

# 获取项目根目录（脚本所在目录的上一级）
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
PROJECT_ROOT="$( cd "$SCRIPT_DIR/.." && pwd )"

# 启用 BuildKit
export DOCKER_BUILDKIT=1

# 版本信息
VERSION="1.0.0"
SCRIPT_NAME=$(basename "$0")

# 显示帮助信息
show_help() {
    echo -e "${GREEN}WeKnora 镜像构建脚本 v${VERSION}${NC}"
    echo -e "${GREEN}用法:${NC} $0 [选项]"
    echo "选项:"
    echo "  -h, --help        显示帮助信息"
    echo "  -a, --all         构建所有核心镜像（默认：app/docreader/frontend/sandbox）"
    echo "  -p, --app         仅构建应用镜像 (fengfan-app)"
    echo "  -d, --docreader   仅构建文档读取器镜像 (fengfan-docreader)"
    echo "  -f, --frontend    仅构建前端镜像 (fengfan-ui)"
    echo "  -s, --sandbox     仅构建沙箱镜像 (weknora-sandbox)"
    echo "  --mcp-erp         构建 ERP MCP 镜像 (fengfan-mcp-erp)"
    echo "  --mcp-oa          构建 OA MCP 镜像 (fengfan-mcp-oa)"
    echo "  --eval-ragas      构建 RAGAS 评测镜像 (fengfan-eval-ragas)"
    echo "  --mcp             构建主 MCP Server 镜像 (fengfan-mcp)"
    echo "  --odl-hybrid      构建 OpenDataLoader Hybrid 镜像 (weknora-odl-hybrid)"
    echo "  --sidecars        构建全部附属镜像 (mcp-erp/mcp-oa/eval-ragas/mcp/odl-hybrid)"
    echo "  -c, --clean       清理所有本地镜像"
    echo "  -v, --version     显示版本信息"
    exit 0
}

# 显示版本信息
show_version() {
    echo -e "${GREEN}WeKnora 镜像构建脚本 v${VERSION}${NC}"
    exit 0
}

# 日志函数
log_info() {
    echo -e "${BLUE}[INFO]${NC} $1"
}

log_warning() {
    echo -e "${YELLOW}[WARNING]${NC} $1"
}

log_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

log_success() {
    echo -e "${GREEN}[SUCCESS]${NC} $1"
}

# 检查Docker是否已安装
check_docker() {
    log_info "检查Docker环境..."
    
    if ! command -v docker &> /dev/null; then
        log_error "未安装Docker，请先安装Docker"
        return 1
    fi
    
    # 检查Docker服务运行状态
    if ! docker info &> /dev/null; then
        log_error "Docker服务未运行，请启动Docker服务"
        return 1
    fi
    
    log_success "Docker环境检查通过"
    return 0
}

# 检测平台
check_platform() {
    log_info "检测系统平台信息..."
    if [ "$(uname -m)" = "x86_64" ]; then
        export PLATFORM="linux/amd64"
        export TARGETARCH="amd64"
    elif [ "$(uname -m)" = "aarch64" ] || [ "$(uname -m)" = "arm64" ]; then
        export PLATFORM="linux/arm64"
        export TARGETARCH="arm64"
    else
        log_warning "未识别的平台类型：$(uname -m)，将使用默认平台 linux/amd64"
        export PLATFORM="linux/amd64"
        export TARGETARCH="amd64"
    fi
    log_info "当前平台：$PLATFORM"
    log_info "当前架构：$TARGETARCH"
}

# 获取版本信息
get_version_info() {
    # 从VERSION文件获取版本号
    if [ -f "VERSION" ]; then
        VERSION=$(cat VERSION | tr -d '\n\r')
    else
        VERSION="unknown"
    fi
    
    # 获取commit ID
    if command -v git >/dev/null 2>&1; then
        COMMIT_ID=$(git rev-parse --short HEAD 2>/dev/null || echo "unknown")
    else
        COMMIT_ID="unknown"
    fi
    
    # 获取构建时间
    BUILD_TIME=$(date -u '+%Y-%m-%d %H:%M:%S UTC')
    
    log_info "版本信息: $VERSION"
    log_info "Commit ID: $COMMIT_ID"
    log_info "构建时间: $BUILD_TIME"
}

# 构建应用镜像
build_app_image() {
    log_info "构建应用镜像 (weknora-app)..."
    
    cd "$PROJECT_ROOT"
    
    # 获取版本信息
    get_version_info

    local app_tags=(
        -t "fengfan-app:${FENGFAN_VERSION:-latest}"
        -t "wechatopenai/weknora-app:latest"
    )
    if [ -n "${REGISTRY_PREFIX:-}" ]; then
        app_tags+=(-t "${REGISTRY_PREFIX%/}/fengfan-app:${FENGFAN_VERSION:-latest}")
    fi

    docker build \
        --platform "$PLATFORM" \
        --build-arg GOPRIVATE_ARG="${GOPRIVATE_ARG:-${GOPRIVATE:-}}" \
        --build-arg GOPROXY_ARG="${GOPROXY_ARG:-${GOPROXY:-https://goproxy.cn,direct}}" \
        --build-arg GOSUMDB_ARG="${GOSUMDB_ARG:-${GOSUMDB:-sum.golang.org}}" \
        --build-arg APK_MIRROR_ARG="${APK_MIRROR_ARG:-${APT_MIRROR:-${DEBIAN_MIRROR:-}}}" \
        --build-arg PIP_INDEX_URL="${PIP_INDEX_URL:-${PYPI_MIRROR:-}}" \
        --build-arg NPM_REGISTRY="${NPM_REGISTRY:-}" \
        --build-arg VERSION_ARG="$VERSION" \
        --build-arg COMMIT_ID_ARG="$COMMIT_ID" \
        --build-arg BUILD_TIME_ARG="$BUILD_TIME" \
        --build-arg WITH_ANYDOC="${WITH_ANYDOC:-1}" \
        --build-arg WITH_BROWSERSKILL="${WITH_BROWSERSKILL:-1}" \
        --build-arg WITH_DUCKDB_EXT="${WITH_DUCKDB_EXT:-1}" \
        --build-arg DUCKDB_EXTENSION_REPO="${DUCKDB_EXTENSION_REPO:-}" \
        --build-arg CARGO_REGISTRIES_CRATES_IO_INDEX="${CARGO_REGISTRIES_CRATES_IO_INDEX:-}" \
        --build-arg RUSTUP_DIST_SERVER="${RUSTUP_DIST_SERVER:-}" \
        --build-arg RUSTUP_UPDATE_ROOT="${RUSTUP_UPDATE_ROOT:-}" \
        ${NODE_IMAGE:+--build-arg NODE_IMAGE="$NODE_IMAGE"} \
        ${GOLANG_IMAGE:+--build-arg GOLANG_IMAGE="$GOLANG_IMAGE"} \
        ${DEBIAN_IMAGE:+--build-arg DEBIAN_IMAGE="$DEBIAN_IMAGE"} \
        ${RUSTUP_INIT_URL:+--build-arg RUSTUP_INIT_URL="$RUSTUP_INIT_URL"} \
        ${BROWSERSKILL_GIT_URL:+--build-arg BROWSERSKILL_GIT_URL="$BROWSERSKILL_GIT_URL"} \
        ${ANYDOC_CRATE_URL:+--build-arg ANYDOC_CRATE_URL="$ANYDOC_CRATE_URL"} \
        -f docker/Dockerfile.app \
        "${app_tags[@]}" \
        .
    
    if [ $? -eq 0 ]; then
        log_success "应用镜像构建成功"
        return 0
    else
        log_error "应用镜像构建失败"
        return 1
    fi
}

# 构建文档读取器镜像
build_docreader_image() {
    log_info "构建文档读取器镜像 (weknora-docreader)..."
    
    cd "$PROJECT_ROOT"

    # 与 app 镜像使用同一份 VERSION 和 Git 提交信息。
    get_version_info

    local docreader_tags=(
        -t "fengfan-docreader:${FENGFAN_VERSION:-latest}"
        -t "wechatopenai/weknora-docreader:latest"
    )
    if [ -n "${REGISTRY_PREFIX:-}" ]; then
        docreader_tags+=(-t "${REGISTRY_PREFIX%/}/fengfan-docreader:${FENGFAN_VERSION:-latest}")
    fi

    docker build \
        --platform "$PLATFORM" \
        --build-arg PLATFORM="$PLATFORM" \
        --build-arg TARGETARCH="$TARGETARCH" \
        --build-arg APT_MIRROR="${APT_MIRROR:-${DEBIAN_MIRROR:-}}" \
        --build-arg PIP_INDEX_URL="${PIP_INDEX_URL:-${PYPI_MIRROR:-}}" \
        --build-arg UV_INDEX_URL="${UV_INDEX_URL:-${PYPI_MIRROR:-}}" \
        --build-arg PROTOC_URL="${PROTOC_URL:-}" \
        --build-arg GRPC_HEALTH_PROBE_URL="${GRPC_HEALTH_PROBE_URL:-}" \
        --build-arg ONNX_PROVIDER="${ONNX_PROVIDER:-cpu}" \
        --build-arg PLAYWRIGHT_DOWNLOAD_HOST="${PLAYWRIGHT_DOWNLOAD_HOST:-}" \
        --build-arg PLAYWRIGHT_WEBKIT_DOWNLOAD_HOST="${PLAYWRIGHT_WEBKIT_DOWNLOAD_HOST:-}" \
        ${PYTHON_IMAGE:+--build-arg PYTHON_IMAGE="$PYTHON_IMAGE"} \
        --build-arg VERSION_ARG="$VERSION" \
        --build-arg COMMIT_ID_ARG="$COMMIT_ID" \
        -f docker/Dockerfile.docreader \
        "${docreader_tags[@]}" \
        .
    
    if [ $? -eq 0 ]; then
        log_success "文档读取器镜像构建成功"
        return 0
    else
        log_error "文档读取器镜像构建失败"
        return 1
    fi
}

# 构建前端镜像（多阶段：npm 在 builder 内执行，无需宿主机预构建 dist）
build_frontend_image() {
    log_info "构建前端镜像 (weknora-ui)..."
    
    cd "$PROJECT_ROOT"
    
    # 获取版本信息（用于注入前端 commit hash）
    get_version_info

    local ui_tags=(
        -t "fengfan-ui:${FENGFAN_VERSION:-latest}"
        -t "wechatopenai/weknora-ui:latest"
    )
    if [ -n "${REGISTRY_PREFIX:-}" ]; then
        ui_tags+=(-t "${REGISTRY_PREFIX%/}/fengfan-ui:${FENGFAN_VERSION:-latest}")
    fi

    docker build \
        --platform "$PLATFORM" \
        --build-arg VITE_FRONTEND_COMMIT="$COMMIT_ID" \
        ${NPM_REGISTRY:+--build-arg NPM_REGISTRY="$NPM_REGISTRY"} \
        ${NODE_MAX_OLD_SPACE_SIZE:+--build-arg NODE_MAX_OLD_SPACE_SIZE="$NODE_MAX_OLD_SPACE_SIZE"} \
        ${FRONTEND_NODE_IMAGE:+--build-arg NODE_BUILDER_IMAGE="$FRONTEND_NODE_IMAGE"} \
        ${FRONTEND_NGINX_IMAGE:+--build-arg NGINX_RUNTIME_IMAGE="$FRONTEND_NGINX_IMAGE"} \
        -f frontend/Dockerfile \
        "${ui_tags[@]}" \
        frontend/
    
    if [ $? -eq 0 ]; then
        log_success "前端镜像构建成功"
        return 0
    else
        log_error "前端镜像构建失败"
        return 1
    fi
}

# 构建沙箱镜像
build_sandbox_image() {
    log_info "构建沙箱镜像 (weknora-sandbox)..."

    cd "$PROJECT_ROOT"

    local sandbox_build_args=(
        --platform "$PLATFORM"
        --build-arg TARGETPLATFORM="$PLATFORM"
        --build-arg APT_MIRROR="${APT_MIRROR:-${DEBIAN_MIRROR:-}}"
        --build-arg NPM_REGISTRY="${NPM_REGISTRY:-}"
        --build-arg PIP_INDEX_URL="${PIP_INDEX_URL:-${PYPI_MIRROR:-}}"
    )
    [ -n "${SANDBOX_NODE_IMAGE:-}" ] && sandbox_build_args+=(--build-arg SANDBOX_NODE_IMAGE="$SANDBOX_NODE_IMAGE")
    [ -n "${SANDBOX_UV_IMAGE:-}" ] && sandbox_build_args+=(--build-arg SANDBOX_UV_IMAGE="$SANDBOX_UV_IMAGE")
    [ -n "${SANDBOX_PYTHON_IMAGE:-}" ] && sandbox_build_args+=(--build-arg SANDBOX_PYTHON_IMAGE="$SANDBOX_PYTHON_IMAGE")
    [ -n "${SANDBOX_CUBE_BASE_IMAGE:-}" ] && sandbox_build_args+=(--build-arg SANDBOX_CUBE_BASE_IMAGE="$SANDBOX_CUBE_BASE_IMAGE")
    [ -n "${CHROME_DEB_URL:-}" ] && sandbox_build_args+=(--build-arg CHROME_DEB_URL="$CHROME_DEB_URL")
    [ -n "${CHROME_APT_MIRROR:-}" ] && sandbox_build_args+=(--build-arg CHROME_APT_MIRROR="$CHROME_APT_MIRROR")
    [ -n "${CHROME_GPG_KEY_URL:-}" ] && sandbox_build_args+=(--build-arg CHROME_GPG_KEY_URL="$CHROME_GPG_KEY_URL")

    # 同时打上 main：默认镜像跟的是 main（见 sandbox.go 的 DefaultDockerImage），
    # 而 Docker 后端只在本地缺失时才去拉，本地不打这个标签就等于白构建。
    docker build \
        "${sandbox_build_args[@]}" \
        -f docker/Dockerfile.sandbox \
        --target sandbox \
        -t wechatopenai/weknora-sandbox:latest \
        -t wechatopenai/weknora-sandbox:main \
        ${REGISTRY_PREFIX:+-t "${REGISTRY_PREFIX%/}/weknora-sandbox:latest"} \
        .

    if [ $? -ne 0 ]; then
        log_error "沙箱镜像构建失败"
        return 1
    fi

    # Cube 从镜像直接构建模板，并以 :49983/health 探活，缺 envd 必然失败，
    # 因此 Cube 用的是注入了 envd 的变体镜像。详见 website-docs/06-development/04-sandbox-deployment.md。
    log_info "构建沙箱镜像 Cube 变体 (weknora-sandbox:main-cube)..."

    docker build \
        "${sandbox_build_args[@]}" \
        -f docker/Dockerfile.sandbox \
        --target cube \
        -t wechatopenai/weknora-sandbox:latest-cube \
        -t wechatopenai/weknora-sandbox:main-cube \
        ${REGISTRY_PREFIX:+-t "${REGISTRY_PREFIX%/}/weknora-sandbox:latest-cube"} \
        .

    if [ $? -ne 0 ]; then
        log_error "沙箱镜像 Cube 变体构建失败"
        return 1
    fi

    # Desktop variant: XFCE + x11vnc + websockify. Tagged for E2B template
    # builds; the Docker backend does not consume this image yet.
    log_info "构建沙箱镜像桌面变体 (weknora-sandbox:main-desktop)..."

    docker build \
        "${sandbox_build_args[@]}" \
        -f docker/Dockerfile.sandbox \
        --target desktop \
        -t wechatopenai/weknora-sandbox:latest-desktop \
        -t wechatopenai/weknora-sandbox:main-desktop \
        ${REGISTRY_PREFIX:+-t "${REGISTRY_PREFIX%/}/weknora-sandbox:latest-desktop"} \
        .

    if [ $? -ne 0 ]; then
        log_error "沙箱镜像桌面变体构建失败"
        return 1
    fi

    log_info "构建沙箱镜像桌面 Cube 变体 (weknora-sandbox:main-desktop-cube)..."

    docker build \
        "${sandbox_build_args[@]}" \
        -f docker/Dockerfile.sandbox \
        --target desktop-cube \
        -t wechatopenai/weknora-sandbox:latest-desktop-cube \
        -t wechatopenai/weknora-sandbox:main-desktop-cube \
        ${REGISTRY_PREFIX:+-t "${REGISTRY_PREFIX%/}/weknora-sandbox:latest-desktop-cube"} \
        .

    if [ $? -eq 0 ]; then
        log_success "沙箱镜像构建成功"
        return 0
    else
        log_error "沙箱镜像桌面 Cube 变体构建失败"
        return 1
    fi
}

# 构建 ERP MCP Server 镜像
build_mcp_erp_image() {
    log_info "构建 ERP MCP Server 镜像 (fengfan-mcp-erp)..."
    cd "$PROJECT_ROOT"

    local tags=(-t "fengfan-mcp-erp:${FENGFAN_VERSION:-latest}")
    if [ -n "${REGISTRY_PREFIX:-}" ]; then
        tags+=(-t "${REGISTRY_PREFIX%/}/fengfan-mcp-erp:${FENGFAN_VERSION:-latest}")
    fi

    docker build \
        --platform "$PLATFORM" \
        --build-arg APT_MIRROR="${APT_MIRROR:-${DEBIAN_MIRROR:-}}" \
        --build-arg PIP_INDEX_URL="${PIP_INDEX_URL:-${PYPI_MIRROR:-}}" \
        ${MCP_BASE_IMAGE:+--build-arg BASE_IMAGE="$MCP_BASE_IMAGE"} \
        -f examples/mcp-erp-server/Dockerfile \
        "${tags[@]}" \
        examples/mcp-erp-server

    if [ $? -eq 0 ]; then
        log_success "ERP MCP Server 镜像构建成功"
        return 0
    else
        log_error "ERP MCP Server 镜像构建失败"
        return 1
    fi
}

# 构建 OA MCP Server 镜像
build_mcp_oa_image() {
    log_info "构建 OA MCP Server 镜像 (fengfan-mcp-oa)..."
    cd "$PROJECT_ROOT"

    local tags=(-t "fengfan-mcp-oa:${FENGFAN_VERSION:-latest}")
    if [ -n "${REGISTRY_PREFIX:-}" ]; then
        tags+=(-t "${REGISTRY_PREFIX%/}/fengfan-mcp-oa:${FENGFAN_VERSION:-latest}")
    fi

    docker build \
        --platform "$PLATFORM" \
        --build-arg APT_MIRROR="${APT_MIRROR:-${DEBIAN_MIRROR:-}}" \
        --build-arg PIP_INDEX_URL="${PIP_INDEX_URL:-${PYPI_MIRROR:-}}" \
        ${MCP_BASE_IMAGE:+--build-arg BASE_IMAGE="$MCP_BASE_IMAGE"} \
        -f examples/mcp-oa-server/Dockerfile \
        "${tags[@]}" \
        examples/mcp-oa-server

    if [ $? -eq 0 ]; then
        log_success "OA MCP Server 镜像构建成功"
        return 0
    else
        log_error "OA MCP Server 镜像构建失败"
        return 1
    fi
}

# 构建 RAGAS 评测微服务镜像
build_eval_ragas_image() {
    log_info "构建 RAGAS 评测微服务镜像 (fengfan-eval-ragas)..."
    cd "$PROJECT_ROOT"

    local tags=(-t "fengfan-eval-ragas:${FENGFAN_VERSION:-latest}")
    if [ -n "${REGISTRY_PREFIX:-}" ]; then
        tags+=(-t "${REGISTRY_PREFIX%/}/fengfan-eval-ragas:${FENGFAN_VERSION:-latest}")
    fi

    docker build \
        --platform "$PLATFORM" \
        --build-arg APT_MIRROR="${APT_MIRROR:-${DEBIAN_MIRROR:-}}" \
        --build-arg PIP_INDEX_URL="${PIP_INDEX_URL:-${PYPI_MIRROR:-}}" \
        ${EVAL_RAGAS_BASE_IMAGE:+--build-arg BASE_IMAGE="$EVAL_RAGAS_BASE_IMAGE"} \
        -f services/eval-ragas/Dockerfile \
        "${tags[@]}" \
        services/eval-ragas

    if [ $? -eq 0 ]; then
        log_success "RAGAS 评测微服务镜像构建成功"
        return 0
    else
        log_error "RAGAS 评测微服务镜像构建失败"
        return 1
    fi
}

# 构建主 MCP Server 镜像
build_mcp_image() {
    log_info "构建主 MCP Server 镜像 (fengfan-mcp)..."
    cd "$PROJECT_ROOT"

    local tags=(-t "fengfan-mcp:${FENGFAN_VERSION:-latest}")
    if [ -n "${REGISTRY_PREFIX:-}" ]; then
        tags+=(-t "${REGISTRY_PREFIX%/}/fengfan-mcp:${FENGFAN_VERSION:-latest}")
    fi

    docker build \
        --platform "$PLATFORM" \
        --build-arg APT_MIRROR="${APT_MIRROR:-${DEBIAN_MIRROR:-}}" \
        --build-arg PIP_INDEX_URL="${PIP_INDEX_URL:-${PYPI_MIRROR:-}}" \
        ${MCP_BASE_IMAGE:+--build-arg BASE_IMAGE="$MCP_BASE_IMAGE"} \
        -f mcp-server/Dockerfile \
        "${tags[@]}" \
        mcp-server

    if [ $? -eq 0 ]; then
        log_success "主 MCP Server 镜像构建成功"
        return 0
    else
        log_error "主 MCP Server 镜像构建失败"
        return 1
    fi
}

# 构建 OpenDataLoader Hybrid 镜像
build_odl_hybrid_image() {
    log_info "构建 OpenDataLoader Hybrid 镜像 (weknora-odl-hybrid)..."
    cd "$PROJECT_ROOT"

    local odl_py_image="${DOCREADER_PYTHON_IMAGE:-${PYTHON_IMAGE:-}}"
    local tags=(
        -t "weknora-odl-hybrid:local"
        -t "fengfan-odl-hybrid:${FENGFAN_VERSION:-latest}"
    )
    if [ -n "${REGISTRY_PREFIX:-}" ]; then
        tags+=(-t "${REGISTRY_PREFIX%/}/fengfan-odl-hybrid:${FENGFAN_VERSION:-latest}")
    fi

    docker build \
        --platform "$PLATFORM" \
        --build-arg APT_MIRROR="${APT_MIRROR:-${DEBIAN_MIRROR:-}}" \
        --build-arg PIP_INDEX_URL="${PIP_INDEX_URL:-${PYPI_MIRROR:-}}" \
        ${odl_py_image:+--build-arg PYTHON_IMAGE="$odl_py_image"} \
        -f docker/Dockerfile.odl-hybrid \
        "${tags[@]}" \
        .

    if [ $? -eq 0 ]; then
        log_success "OpenDataLoader Hybrid 镜像构建成功"
        return 0
    else
        log_error "OpenDataLoader Hybrid 镜像构建失败"
        return 1
    fi
}

# 构建全部附属镜像
build_sidecar_images() {
    log_info "开始构建所有附属镜像 (mcp-erp/mcp-oa/eval-ragas/mcp/odl-hybrid)..."
    local rc=0
    build_mcp_erp_image || rc=1
    build_mcp_oa_image || rc=1
    build_eval_ragas_image || rc=1
    build_mcp_image || rc=1
    build_odl_hybrid_image || rc=1
    if [ $rc -eq 0 ]; then
        log_success "所有附属镜像构建完成！"
    else
        log_error "部分附属镜像构建失败"
    fi
    return $rc
}

# 构建所有镜像
build_all_images() {
    log_info "开始构建所有镜像..."

    local app_result=0
    local docreader_result=0
    local frontend_result=0
    local sandbox_result=0

    # 构建应用镜像
    build_app_image
    app_result=$?

    # 构建文档读取器镜像
    build_docreader_image
    docreader_result=$?

    # 构建前端镜像
    build_frontend_image
    frontend_result=$?

    # 构建沙箱镜像
    build_sandbox_image
    sandbox_result=$?

    # 显示构建结果
    echo ""
    log_info "=== 构建结果 ==="
    if [ $app_result -eq 0 ]; then
        log_success "✓ 应用镜像构建成功"
    else
        log_error "✗ 应用镜像构建失败"
    fi

    if [ $docreader_result -eq 0 ]; then
        log_success "✓ 文档读取器镜像构建成功"
    else
        log_error "✗ 文档读取器镜像构建失败"
    fi

    if [ $frontend_result -eq 0 ]; then
        log_success "✓ 前端镜像构建成功"
    else
        log_error "✗ 前端镜像构建失败"
    fi

    if [ $sandbox_result -eq 0 ]; then
        log_success "✓ 沙箱镜像构建成功"
    else
        log_error "✗ 沙箱镜像构建失败"
    fi

    if [ $app_result -eq 0 ] && [ $docreader_result -eq 0 ] && [ $frontend_result -eq 0 ] && [ $sandbox_result -eq 0 ]; then
        log_success "所有镜像构建完成！"
        return 0
    else
        log_error "部分镜像构建失败"
        return 1
    fi
}

# 清理本地镜像
clean_images() {
    log_info "清理本地风帆 / WeKnora 镜像..."
    local ff_ver="${FENGFAN_VERSION:-latest}"
    local fengfan_repos=(
        "fengfan-app"
        "fengfan-docreader"
        "fengfan-ui"
        "fengfan-mcp-erp"
        "fengfan-mcp-oa"
        "fengfan-eval-ragas"
        "fengfan-mcp"
        "fengfan-odl-hybrid"
    )
    local legacy_images=(
        "wechatopenai/weknora-app:latest"
        "wechatopenai/weknora-docreader:latest"
        "wechatopenai/weknora-ui:latest"
        "wechatopenai/weknora-sandbox:latest"
        "wechatopenai/weknora-sandbox:latest-cube"
        "wechatopenai/weknora-sandbox:latest-desktop"
        "wechatopenai/weknora-sandbox:latest-desktop-cube"
        "wechatopenai/weknora-sandbox:main"
        "wechatopenai/weknora-sandbox:main-cube"
        "wechatopenai/weknora-sandbox:main-desktop"
        "wechatopenai/weknora-sandbox:main-desktop-cube"
        "weknora-odl-hybrid:local"
    )
    local targets=("${legacy_images[@]}")
    local repo
    for repo in "${fengfan_repos[@]}"; do
        targets+=("${repo}:${ff_ver}")
        if [ "${ff_ver}" != "latest" ]; then
            targets+=("${repo}:latest")
        fi
        if [ -n "${REGISTRY_PREFIX:-}" ]; then
            targets+=("${REGISTRY_PREFIX%/}/${repo}:${ff_ver}")
        fi
    done

    # 停止并删除相关容器
    log_info "停止并删除相关容器..."
    local img cids
    for img in "${targets[@]}"; do
        cids=$(docker ps -q --filter "ancestor=${img}" 2>/dev/null || true)
        [ -n "$cids" ] && docker stop $cids 2>/dev/null || true
        cids=$(docker ps -aq --filter "ancestor=${img}" 2>/dev/null || true)
        [ -n "$cids" ] && docker rm $cids 2>/dev/null || true
    done

    # 删除镜像
    log_info "删除本地镜像..."
    for img in "${targets[@]}"; do
        docker rmi "$img" 2>/dev/null || true
    done
    
    docker image prune -f
    
    log_success "镜像清理完成"
    return 0
}

# 解析命令行参数
BUILD_ALL=false
BUILD_APP=false
BUILD_DOCREADER=false
BUILD_FRONTEND=false
BUILD_SANDBOX=false
BUILD_MCP_ERP=false
BUILD_MCP_OA=false
BUILD_EVAL_RAGAS=false
BUILD_MCP=false
BUILD_ODL_HYBRID=false
BUILD_SIDECARS=false
CLEAN_IMAGES=false

# 没有参数时默认构建所有核心镜像
if [ $# -eq 0 ]; then
    BUILD_ALL=true
fi

while [ "$1" != "" ]; do
    case $1 in
        -h | --help )       show_help
                            ;;
        -a | --all )        BUILD_ALL=true
                            ;;
        -p | --app )        BUILD_APP=true
                            ;;
        -d | --docreader )  BUILD_DOCREADER=true
                            ;;
        -f | --frontend )   BUILD_FRONTEND=true
                            ;;
        -s | --sandbox )    BUILD_SANDBOX=true
                            ;;
        --mcp-erp )         BUILD_MCP_ERP=true
                            ;;
        --mcp-oa )          BUILD_MCP_OA=true
                            ;;
        --eval-ragas )      BUILD_EVAL_RAGAS=true
                            ;;
        --mcp )             BUILD_MCP=true
                            ;;
        --odl-hybrid )      BUILD_ODL_HYBRID=true
                            ;;
        --sidecars )        BUILD_SIDECARS=true
                            ;;
        -c | --clean )      CLEAN_IMAGES=true
                            ;;
        -v | --version )    show_version
                            ;;
        * )                 log_error "未知选项: $1"
                            show_help
                            ;;
    esac
    shift
done

# 检查Docker环境
check_docker
if [ $? -ne 0 ]; then
    exit 1
fi

# 检测平台
check_platform

# 执行清理操作
if [ "$CLEAN_IMAGES" = true ]; then
    clean_images
    exit $?
fi

# 执行构建操作
rc=0
if [ "$BUILD_ALL" = true ]; then
    build_all_images || rc=1
fi

if [ "$BUILD_APP" = true ]; then
    build_app_image || rc=1
fi

if [ "$BUILD_DOCREADER" = true ]; then
    build_docreader_image || rc=1
fi

if [ "$BUILD_FRONTEND" = true ]; then
    build_frontend_image || rc=1
fi

if [ "$BUILD_SANDBOX" = true ]; then
    build_sandbox_image || rc=1
fi

if [ "$BUILD_SIDECARS" = true ]; then
    build_sidecar_images || rc=1
fi

if [ "$BUILD_MCP_ERP" = true ]; then
    build_mcp_erp_image || rc=1
fi

if [ "$BUILD_MCP_OA" = true ]; then
    build_mcp_oa_image || rc=1
fi

if [ "$BUILD_EVAL_RAGAS" = true ]; then
    build_eval_ragas_image || rc=1
fi

if [ "$BUILD_MCP" = true ]; then
    build_mcp_image || rc=1
fi

if [ "$BUILD_ODL_HYBRID" = true ]; then
    build_odl_hybrid_image || rc=1
fi

exit $rc
